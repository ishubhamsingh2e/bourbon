package commands

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/fsnotify/fsnotify"
	"github.com/ishubhamsingh2e/bourbon/cli/internal/config"
	"github.com/spf13/cobra"
)

type devAction int

const (
	devActionIgnore devAction = iota
	devActionRestart
	devActionRebuild
)

func isIgnoredDir(path string) bool {
	base := filepath.Base(path)
	if strings.HasPrefix(base, ".") && base != "." {
		return true
	}
	switch base {
	case "storage", "tmp", "node_modules", "vendor", "bin":
		return true
	}
	return false
}

func classifyDevChange(path string, rebuildTemplates bool) devAction {
	base := filepath.Base(path)
	if base == ".env" || strings.HasPrefix(base, ".env.") {
		return devActionRestart
	}
	if base == "go.mod" || base == "go.work" {
		return devActionRebuild
	}
	if strings.HasSuffix(strings.ToLower(base), "_test.go") {
		return devActionIgnore
	}

	switch strings.ToLower(filepath.Ext(path)) {
	case ".go":
		return devActionRebuild
	case ".html", ".tmpl":
		if rebuildTemplates {
			return devActionRebuild
		}
		return devActionIgnore
	default:
		return devActionIgnore
	}
}

func projectEmbedsTemplates(rootDir string) bool {
	found := false
	_ = filepath.WalkDir(rootDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || found {
			return nil
		}
		if d.IsDir() {
			if isIgnoredDir(path) {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(d.Name(), ".go") && !strings.HasSuffix(d.Name(), "_test.go") {
			if raw, readErr := os.ReadFile(path); readErr == nil && strings.Contains(string(raw), "//go:embed") {
				found = true
			}
		}
		return nil
	})
	return found
}

type devProxy struct {
	target   atomic.Pointer[url.URL]
	proxy    *httputil.ReverseProxy
	swapping atomic.Bool
	swapMu   sync.Mutex
	swapCond *sync.Cond
}

func newDevProxy() *devProxy {
	p := &devProxy{}
	p.swapCond = sync.NewCond(&p.swapMu)
	p.proxy = &httputil.ReverseProxy{
		FlushInterval: -1,
		Rewrite: func(pr *httputil.ProxyRequest) {
			if t := p.target.Load(); t != nil {
				pr.SetURL(t)
				pr.SetXForwarded()
				pr.Out.Host = pr.In.Host
			}
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			http.Error(w, fmt.Sprintf("bourbon dev upstream unavailable: %v", err), http.StatusBadGateway)
		},
	}
	return p
}

func (p *devProxy) SetSwapping(active bool) {
	p.swapMu.Lock()
	p.swapping.Store(active)
	if !active {
		p.swapCond.Broadcast()
	}
	p.swapMu.Unlock()
}

func (p *devProxy) SetTarget(u *url.URL) {
	p.swapMu.Lock()
	p.target.Store(u)
	p.swapping.Store(false)
	p.swapCond.Broadcast()
	p.swapMu.Unlock()
}

func (p *devProxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	p.swapMu.Lock()
	deadline := time.Now().Add(5 * time.Second)
	for (p.swapping.Load() || p.target.Load() == nil) && time.Now().Before(deadline) {
		timer := time.AfterFunc(100*time.Millisecond, func() {
			p.swapMu.Lock()
			p.swapCond.Broadcast()
			p.swapMu.Unlock()
		})
		p.swapCond.Wait()
		timer.Stop()
		if r.Context().Err() != nil {
			p.swapMu.Unlock()
			return
		}
	}
	t := p.target.Load()
	p.swapMu.Unlock()

	if t == nil {
		http.Error(w, "bourbon dev server is starting or failed to build", http.StatusServiceUnavailable)
		return
	}
	p.proxy.ServeHTTP(w, r)
}

func freeLoopbackPort() (int, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer func() { _ = ln.Close() }()
	return ln.Addr().(*net.TCPAddr).Port, nil
}

func waitTCPReady(ctx context.Context, addr string, exitCh <-chan error) error {
	ticker := time.NewTicker(25 * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case err := <-exitCh:
			if err != nil {
				return fmt.Errorf("process exited before becoming ready: %w", err)
			}
			return errors.New("process exited before becoming ready")
		case <-ticker.C:
			conn, err := net.DialTimeout("tcp", addr, 100*time.Millisecond)
			if err == nil {
				_ = conn.Close()
				return nil
			}
		}
	}
}

type managedChild struct {
	cmd    *exec.Cmd
	exitCh chan error
}

// DevProcessManager oversees incremental builds and zero-downtime blue-green swaps.
type DevProcessManager struct {
	rootDir    string
	entrypoint string
	tmpDir     string
	binPath    string
	proxy      *devProxy
	child      *managedChild
	buildSeq   int
	mu         sync.Mutex
}

func (m *DevProcessManager) Build() (string, error) {
	target := m.entrypoint
	if target == "" {
		target = "."
	}
	m.buildSeq++
	outPath := filepath.Join(m.tmpDir, fmt.Sprintf("server-%d", m.buildSeq%2))
	buildCmd := exec.Command("go", "build", "-o", outPath, target)
	buildCmd.Dir = m.rootDir
	out, err := buildCmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("%s", strings.TrimSpace(string(out)))
	}
	return outPath, nil
}

func (m *DevProcessManager) Apply(action devAction) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	binPath := m.binPath
	if action == devActionRebuild || binPath == "" {
		built, err := m.Build()
		if err != nil {
			fmt.Printf("\n[bourbon] Build failed:\n%s\n\n", err.Error())
			return err
		}
		binPath = built
		m.binPath = built
	}

	if m.proxy == nil {
		return m.restartDirect(binPath)
	}
	return m.swapBehindProxy(binPath)
}

func (m *DevProcessManager) restartDirect(binPath string) error {
	m.stopChild(m.child)
	m.child = nil

	child := exec.Command(binPath)
	child.Dir = m.rootDir
	child.Stdout = os.Stdout
	child.Stderr = os.Stderr
	child.Stdin = os.Stdin
	child.Env = append(os.Environ(), "APP_ENV=development")

	if err := child.Start(); err != nil {
		fmt.Printf("[bourbon] Failed starting server: %v\n", err)
		return err
	}
	exitCh := make(chan error, 1)
	go func() { exitCh <- child.Wait() }()
	m.child = &managedChild{cmd: child, exitCh: exitCh}
	fmt.Println("[bourbon] Server started (watching for changes)")
	return nil
}

func (m *DevProcessManager) swapBehindProxy(binPath string) error {
	port, err := freeLoopbackPort()
	if err != nil {
		return err
	}
	upstreamAddr := fmt.Sprintf("127.0.0.1:%d", port)
	portStr := strconv.Itoa(port)

	child := exec.Command(binPath)
	child.Dir = m.rootDir
	child.Stdout = os.Stdout
	child.Stderr = os.Stderr
	child.Stdin = os.Stdin
	child.Env = append(os.Environ(),
		"APP_ENV=development",
		"HOST=127.0.0.1",
		"HTTP_HOST=127.0.0.1",
		"PORT="+portStr,
		"HTTP_PORT="+portStr,
	)

	if err := child.Start(); err != nil {
		fmt.Printf("[bourbon] Failed starting server: %v\n", err)
		return err
	}

	exitCh := make(chan error, 1)
	go func() { exitCh <- child.Wait() }()

	readyCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := waitTCPReady(readyCtx, upstreamAddr, exitCh); err != nil {
		nextChild := &managedChild{cmd: child, exitCh: exitCh}
		m.stopChild(nextChild)
		fmt.Printf("[bourbon] New server failed readiness check: %v\n", err)
		return err
	}

	u, _ := url.Parse("http://" + upstreamAddr)
	m.proxy.SetSwapping(true)
	prev := m.child
	m.child = &managedChild{cmd: child, exitCh: exitCh}
	m.proxy.SetTarget(u)

	if prev != nil {
		go m.stopChild(prev)
	}
	fmt.Printf("[bourbon] Live server swapped -> %s (watching for changes)\n", upstreamAddr)
	return nil
}

func (m *DevProcessManager) stopChild(mc *managedChild) {
	if mc == nil || mc.cmd == nil || mc.cmd.Process == nil {
		return
	}
	_ = mc.cmd.Process.Signal(os.Interrupt)
	select {
	case <-mc.exitCh:
	case <-time.After(1 * time.Second):
		_ = mc.cmd.Process.Kill()
		_ = <-mc.exitCh
	}
}

func (m *DevProcessManager) Stop() {
	m.mu.Lock()
	child := m.child
	m.child = nil
	m.mu.Unlock()
	m.stopChild(child)
}

func newDevCmd() *cobra.Command {
	var dryRun bool
	var noProxy bool
	var rebuildOnTemplates bool
	var mainPkg string
	var addr string

	devCmd := &cobra.Command{
		Use:   "dev",
		Short: "Start the live-reload development server with file watching",
		Long:  "Incrementally compile Go changes and perform zero-downtime process swaps behind a live dev proxy.",
		Example: `  bourbon app dev
  bourbon app dev --main ./cmd/api --addr :8080
  bourbon dev --dry-run`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			rootDir, manifest, err := config.FindProjectRoot(".")
			if err != nil {
				return err
			}

			appName := "app"
			if manifest != nil && manifest.Project.Name != "" {
				appName = manifest.Project.Name
			}
			entrypoint := mainPkg
			if entrypoint == "" && manifest != nil && manifest.Project.Entrypoint != "" {
				entrypoint = manifest.Project.Entrypoint
			}
			if entrypoint == "" {
				entrypoint = "."
			}

			watchTemplates := rebuildOnTemplates || projectEmbedsTemplates(rootDir)

			cmd.Printf("Bourbon Dev Server starting for '%s' (%s)...\n", appName, entrypoint)
			if !noProxy {
				cmd.Printf("Proxy listening on %s (zero-downtime reloads enabled)\n", addr)
			}

			if dryRun {
				cmd.Println("Dry-run dev mode completed successfully.")
				return nil
			}

			if _, err := exec.LookPath("go"); err != nil {
				return fmt.Errorf("'go' executable not found in PATH")
			}

			tmpDir, err := os.MkdirTemp("", "bourbon-dev-*")
			if err != nil {
				return err
			}
			defer func() { _ = os.RemoveAll(tmpDir) }()

			var proxy *devProxy
			var proxySrv *http.Server
			if !noProxy {
				proxy = newDevProxy()
				proxySrv = &http.Server{
					Addr:    addr,
					Handler: proxy,
				}
				ln, listenErr := net.Listen("tcp", addr)
				if listenErr != nil {
					return fmt.Errorf("failed binding dev proxy on %s: %w", addr, listenErr)
				}
				go func() {
					if serveErr := proxySrv.Serve(ln); serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
						cmd.Printf("[bourbon] Proxy error: %v\n", serveErr)
					}
				}()
				defer func() {
					shutCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
					defer cancel()
					_ = proxySrv.Shutdown(shutCtx)
				}()
			}

			mgr := &DevProcessManager{
				rootDir:    rootDir,
				entrypoint: entrypoint,
				tmpDir:     tmpDir,
				proxy:      proxy,
			}
			defer mgr.Stop()

			if err := mgr.Apply(devActionRebuild); err != nil {
				cmd.Println("[bourbon] Initial build had errors; waiting for file changes to retry...")
			}

			watcher, err := fsnotify.NewWatcher()
			if err != nil {
				return fmt.Errorf("failed creating file watcher: %w", err)
			}
			defer func() { _ = watcher.Close() }()

			err = filepath.WalkDir(rootDir, func(path string, d fs.DirEntry, walkErr error) error {
				if walkErr != nil {
					return walkErr
				}
				if d.IsDir() {
					if isIgnoredDir(path) {
						return filepath.SkipDir
					}
					return watcher.Add(path)
				}
				return nil
			})
			if err != nil {
				return fmt.Errorf("failed scanning directories: %w", err)
			}

			sigChan := make(chan os.Signal, 1)
			signal.Notify(sigChan, os.Interrupt, syscall.SIGTERM)

			var pendingMu sync.Mutex
			var pendingAction devAction
			var debounceTimer *time.Timer
			triggerCh := make(chan struct{}, 1)
			doneCh := make(chan struct{})

			go func() {
				defer close(doneCh)
				for range triggerCh {
					pendingMu.Lock()
					action := pendingAction
					pendingAction = devActionIgnore
					pendingMu.Unlock()
					if action != devActionIgnore {
						_ = mgr.Apply(action)
					}
				}
			}()

			scheduleAction := func(action devAction) {
				pendingMu.Lock()
				if action > pendingAction {
					pendingAction = action
				}
				if debounceTimer != nil {
					debounceTimer.Stop()
				}
				debounceTimer = time.AfterFunc(150*time.Millisecond, func() {
					select {
					case triggerCh <- struct{}{}:
					default:
					}
				})
				pendingMu.Unlock()
			}

			for {
				select {
				case <-sigChan:
					cmd.Println("\n[bourbon] Shutting down dev server...")
					pendingMu.Lock()
					if debounceTimer != nil {
						debounceTimer.Stop()
					}
					pendingMu.Unlock()
					close(triggerCh)
					<-doneCh
					return nil
				case watchErr, ok := <-watcher.Errors:
					if !ok {
						close(triggerCh)
						<-doneCh
						return nil
					}
					cmd.Printf("[bourbon] Watcher error: %v\n", watchErr)
				case event, ok := <-watcher.Events:
					if !ok {
						close(triggerCh)
						<-doneCh
						return nil
					}

					if event.Has(fsnotify.Create) {
						if fi, statErr := os.Stat(event.Name); statErr == nil && fi.IsDir() {
							if !isIgnoredDir(event.Name) {
								_ = watcher.Add(event.Name)
							}
							continue
						}
					}

					if action := classifyDevChange(event.Name, watchTemplates); action != devActionIgnore {
						scheduleAction(action)
					}
				}
			}
		},
	}

	devCmd.Flags().BoolVar(&dryRun, "dry-run", false, "Validate entrypoint and print dev configuration without running")
	devCmd.Flags().BoolVar(&noProxy, "no-proxy", false, "Run child process directly on its configured port without the zero-downtime proxy")
	devCmd.Flags().BoolVar(&rebuildOnTemplates, "rebuild-on-templates", false, "Rebuild binary when .html/.tmpl files change (auto-enabled when //go:embed is detected)")
	devCmd.Flags().StringVar(&mainPkg, "main", "", "Override package entrypoint to build and run (e.g., ./cmd/api)")
	devCmd.Flags().StringVar(&addr, "addr", ":8080", "Public listen address for the dev proxy")
	return devCmd
}

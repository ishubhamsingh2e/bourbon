package commands

import (
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/fsnotify/fsnotify"
	"github.com/ishubhamsingh2e/bourbon/cli/internal/config"
	"github.com/spf13/cobra"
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

func isWatchedFile(path string) bool {
	ext := strings.ToLower(filepath.Ext(path))
	base := filepath.Base(path)

	// Explicitly exclude .sql per instructions
	if ext == ".sql" {
		return false
	}

	if base == ".env" || strings.HasPrefix(base, ".env.") {
		return true
	}

	switch ext {
	case ".go", ".html", ".yaml", ".yml":
		return true
	}
	return false
}

// DevProcessManager oversees compiling and executing the application process.
type DevProcessManager struct {
	rootDir    string
	entrypoint string
	tmpBinary  string
	cmd        *exec.Cmd
	mu         sync.Mutex
}

func (m *DevProcessManager) Build() error {
	target := m.entrypoint
	if target == "" {
		target = "."
	}
	buildCmd := exec.Command("go", "build", "-o", m.tmpBinary, target)
	buildCmd.Dir = m.rootDir
	out, err := buildCmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s", strings.TrimSpace(string(out)))
	}
	return nil
}

func (m *DevProcessManager) Restart() error {
	m.mu.Lock()
	defer m.mu.Unlock()

	// 1. Build first (resilient: do not terminate running server if build fails)
	if err := m.Build(); err != nil {
		fmt.Printf("\n[bourbon] Build failed:\n%s\n\n", err.Error())
		return err
	}

	// 2. Build succeeded: stop previous process
	m.stopCurrent()

	// 3. Start new server process
	child := exec.Command(m.tmpBinary)
	child.Dir = m.rootDir
	child.Stdout = os.Stdout
	child.Stderr = os.Stderr
	child.Stdin = os.Stdin
	child.Env = append(os.Environ(), "APP_ENV=development")

	if err := child.Start(); err != nil {
		fmt.Printf("[bourbon] Failed starting server: %v\n", err)
		return err
	}

	m.cmd = child
	fmt.Println("[bourbon] Server started (watching for changes)")
	return nil
}

func (m *DevProcessManager) stopCurrent() {
	if m.cmd != nil && m.cmd.Process != nil {
		_ = m.cmd.Process.Signal(os.Interrupt)

		done := make(chan error, 1)
		go func() {
			done <- m.cmd.Wait()
		}()

		select {
		case <-done:
		case <-time.After(1 * time.Second):
			_ = m.cmd.Process.Kill()
		}
		m.cmd = nil
	}
}

func (m *DevProcessManager) Stop() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.stopCurrent()
	if m.tmpBinary != "" {
		_ = os.Remove(m.tmpBinary)
	}
}

func newDevCmd() *cobra.Command {
	var dryRun bool
	var mainPkg string

	devCmd := &cobra.Command{
		Use:   "dev",
		Short: "Start the live-reload development server with file watching",
		Long:  "Compile and run your project entrypoint, automatically rebuilding and restarting on .go, .html, .env, or .yaml file changes.",
		Example: `  bourbon app dev
  bourbon app dev --main ./cmd/api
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

			cmd.Printf("Bourbon Dev Server starting for '%s' (%s)...\n", appName, entrypoint)
			cmd.Println("Watching file changes (.go, .html, .env, .yaml)...")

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
			defer os.RemoveAll(tmpDir)

			tmpBinary := filepath.Join(tmpDir, "server")
			mgr := &DevProcessManager{
				rootDir:    rootDir,
				entrypoint: entrypoint,
				tmpBinary:  tmpBinary,
			}
			defer mgr.Stop()

			// Initial build and launch
			if err := mgr.Restart(); err != nil {
				cmd.Println("[bourbon] Initial build had errors; waiting for file changes to retry...")
			}

			watcher, err := fsnotify.NewWatcher()
			if err != nil {
				return fmt.Errorf("failed creating file watcher: %w", err)
			}
			defer watcher.Close()

			// Recursively add directories to watch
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

			var debounceTimer *time.Timer
			var debounceMu sync.Mutex

			for {
				select {
				case <-sigChan:
					cmd.Println("\n[bourbon] Shutting down dev server...")
					return nil
				case watchErr, ok := <-watcher.Errors:
					if !ok {
						return nil
					}
					cmd.Printf("[bourbon] Watcher error: %v\n", watchErr)
				case event, ok := <-watcher.Events:
					if !ok {
						return nil
					}

					// If new directory created, watch it
					if event.Has(fsnotify.Create) {
						if fi, err := os.Stat(event.Name); err == nil && fi.IsDir() {
							if !isIgnoredDir(event.Name) {
								_ = watcher.Add(event.Name)
							}
							continue
						}
					}

					if !isWatchedFile(event.Name) {
						continue
					}

					// Debounce restarts
					debounceMu.Lock()
					if debounceTimer != nil {
						debounceTimer.Stop()
					}
					debounceTimer = time.AfterFunc(200*time.Millisecond, func() {
						relPath, _ := filepath.Rel(rootDir, event.Name)
						fmt.Printf("\n[bourbon] Change detected: %s (rebuilding...)\n", relPath)
						_ = mgr.Restart()
					})
					debounceMu.Unlock()
				}
			}
		},
	}

	devCmd.Flags().BoolVar(&dryRun, "dry-run", false, "Simulate dev server startup without blocking")
	devCmd.Flags().StringVar(&mainPkg, "main", "", "Override Go main package entrypoint (e.g. ./cmd/api)")
	return devCmd
}

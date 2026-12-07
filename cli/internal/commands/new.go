package commands

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/ishubhamsingh2e/bourbon/cli/internal/config"
	"github.com/ishubhamsingh2e/bourbon/cli/internal/generator"
	"github.com/spf13/cobra"
)

func newNewCmd() *cobra.Command {
	var (
		profile     string
		kind        string
		structure   string
		db          string
		cache       string
		auth        string
		module      string
		useDefaults bool
		noRemember  bool
		interactive bool
		workspace   bool
	)

	newCmd := &cobra.Command{
		Use:     "new [project-name]",
		Aliases: []string{"create"},
		Short:   "Create a new Bourbon application project",
		Long:    "Scaffold a new Bourbon application. Run without arguments or with -i to configure the project interactively.",
		Example: `  bourbon project new
  bourbon new shop-api --profile=api --structure=feature --db=sqlite
  bourbon new -i`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			selectedProfile := "fullstack"
			if kind != "" {
				selectedProfile = kind
			}
			selectedStructure := "feature"
			selectedDB := "sqlite"
			selectedCache := "none"
			selectedAuth := "none"

			if prefs, err := config.LoadPreferences(); err == nil {
				if useDefaults || len(args) == 0 || interactive {
					if prefs.Profile != "" {
						selectedProfile = prefs.Profile
					}
					if prefs.Structure != "" {
						selectedStructure = prefs.Structure
					}
					if prefs.Database != "" {
						selectedDB = prefs.Database
					}
					if prefs.Cache != "" {
						selectedCache = prefs.Cache
					}
					if prefs.Auth != "" {
						selectedAuth = prefs.Auth
					}
				}
			}

			if profile != "" {
				selectedProfile = profile
			}
			if structure != "" {
				selectedStructure = structure
			}
			if db != "" {
				selectedDB = db
			}
			if cache != "" {
				selectedCache = cache
			}
			if auth != "" {
				selectedAuth = auth
			}

			var projectName string
			if len(args) > 0 {
				projectName = strings.TrimSpace(args[0])
			}

			if projectName == "" || interactive {
				if !isInteractiveInput(cmd, interactive) {
					return fmt.Errorf("missing <project-name> (pass a name or run in an interactive terminal)")
				}

				reader := bufio.NewReader(cmd.InOrStdin())
				out := cmd.OutOrStdout()

				var pErr error
				if projectName, pErr = promptLine(reader, out, "Project name", projectName); pErr != nil {
					return pErr
				}
				if strings.TrimSpace(projectName) == "" {
					return fmt.Errorf("project name cannot be empty")
				}

				defMod := module
				if defMod == "" {
					defMod = projectName
				}
				if module, pErr = promptLine(reader, out, "Go module path", defMod); pErr != nil {
					return pErr
				}
				if profile == "" {
					selectedProfile, _ = promptChoice(reader, out, "Profile", []string{"fullstack", "api", "web", "worker"}, selectedProfile)
				}
				if structure == "" {
					selectedStructure, _ = promptChoice(reader, out, "Structure", []string{"feature", "layered", "hexagonal", "minimal"}, selectedStructure)
				}
				if db == "" {
					selectedDB, _ = promptChoice(reader, out, "Database", []string{"sqlite", "postgres", "mysql", "none"}, selectedDB)
				}
				if cache == "" {
					selectedCache, _ = promptChoice(reader, out, "Cache", []string{"memory", "none"}, selectedCache)
				}
				if auth == "" {
					selectedAuth, _ = promptChoice(reader, out, "Auth", []string{"jwt", "session", "none"}, selectedAuth)
				}
				if !workspace {
					workspace = promptConfirm(reader, out, "Initialize Go workspace (go.work)?", false)
				}
			}

			targetDir := projectName
			if module == "" {
				module = projectName
			}

			if !noRemember {
				_ = config.SavePreferences(&config.Preferences{
					Profile:   selectedProfile,
					Structure: selectedStructure,
					Database:  selectedDB,
					Cache:     selectedCache,
					Auth:      selectedAuth,
				})
			}

			// 3. Create Project Directory
			if err := os.MkdirAll(targetDir, 0755); err != nil {
				return fmt.Errorf("failed creating directory '%s': %w", targetDir, err)
			}

			eng := generator.New()

			// 4. Build and Write Manifest (bourbon.yaml)
			manifest := config.DefaultManifest(projectName, module, selectedProfile, selectedStructure)
			if err := os.WriteFile(filepath.Join(targetDir, "bourbon.yaml"), []byte(manifest.FormatYAML()), 0644); err != nil {
				return fmt.Errorf("failed writing bourbon.yaml: %w", err)
			}

			// 5. Compute default URLs based on choices
			defaultDBURL := ""
			switch selectedDB {
			case "sqlite":
				defaultDBURL = "file:storage.db?cache=shared&mode=rwc"
			case "postgres":
				defaultDBURL = fmt.Sprintf("postgres://postgres:postgres@localhost:5432/%s_dev?sslmode=disable", eng.RenderString("snake", projectName))
			case "mysql":
				defaultDBURL = fmt.Sprintf("root:root@tcp(localhost:3306)/%s_dev?parseTime=true", eng.RenderString("snake", projectName))
			}

			// 6. Dynamically build .env and .env.example with only selected options
			var envBuf strings.Builder
			envBuf.WriteString(fmt.Sprintf("APP_NAME=%s\nAPP_ENV=development\nPORT=8080\nHOST=0.0.0.0\n", projectName))

			if selectedDB != "none" && selectedDB != "" {
				envBuf.WriteString(fmt.Sprintf("\n# Database Configuration\nDB_DRIVER=%s\nDATABASE_URL=%s\n", selectedDB, defaultDBURL))
			}

			if selectedCache != "none" && selectedCache != "" {
				envBuf.WriteString(fmt.Sprintf("\n# Cache Configuration\nCACHE_DRIVER=%s\n", selectedCache))
			}

			if selectedAuth != "none" && selectedAuth != "" {
				envBuf.WriteString(fmt.Sprintf("\n# Security & Authentication\nAUTH_STRATEGY=%s\n", selectedAuth))
				switch selectedAuth {
				case "jwt":
					envBuf.WriteString("JWT_SECRET=bourbon-super-secret-development-key-change-in-prod\n")
				case "session":
					envBuf.WriteString("SESSION_SECRET=bourbon-session-development-key-change-in-prod\n")
				}
			}

			envContent := envBuf.String()
			_ = os.WriteFile(filepath.Join(targetDir, ".env"), []byte(envContent), 0644)
			_ = os.WriteFile(filepath.Join(targetDir, ".env.example"), []byte(envContent), 0644)

			// 7. Write go.mod
			goModContent := fmt.Sprintf("module %s\n\ngo 1.25.0\n\nrequire (\n\tgithub.com/ishubhamsingh2e/bourbon/framework v%s\n", module, Version)
			if selectedDB == "sqlite" || selectedDB == "postgres" || selectedDB == "mysql" {
				goModContent += fmt.Sprintf("\tgithub.com/ishubhamsingh2e/bourbon/adapters/%s v%s\n", selectedDB, Version)
			}
			goModContent += ")\n"
			// ponytail: explicit BOURBON_ROOT opt-in only; auto-detecting local clones leaks machine-specific replace directives
			if root := os.Getenv("BOURBON_ROOT"); root != "" {
				if absRoot, err := filepath.Abs(root); err == nil {
					goModContent += fmt.Sprintf("\nreplace github.com/ishubhamsingh2e/bourbon/framework => %s\n", filepath.Join(absRoot, "framework"))
					if selectedDB == "sqlite" || selectedDB == "postgres" || selectedDB == "mysql" {
						goModContent += fmt.Sprintf("replace github.com/ishubhamsingh2e/bourbon/adapters/%s => %s\n", selectedDB, filepath.Join(absRoot, "adapters", selectedDB))
					}
				}
			}

			if err := os.WriteFile(filepath.Join(targetDir, "go.mod"), []byte(goModContent), 0644); err != nil {
				return fmt.Errorf("failed writing go.mod: %w", err)
			}

			// 8. Create config/ directory and settings.go tailored strictly to selected options
			cfgDir := filepath.Join(targetDir, "config")
			if err := os.MkdirAll(cfgDir, 0755); err != nil {
				return err
			}

			var structFields strings.Builder
			var driverMethods strings.Builder

			structFields.WriteString(fmt.Sprintf("	AppName     string `env:\"APP_NAME,default=%s\"`\n", projectName))
			structFields.WriteString("	Environment string `env:\"APP_ENV,default=development\"`\n")
			structFields.WriteString("	Port        int    `env:\"PORT,default=8080\"`\n")
			structFields.WriteString("	Host        string `env:\"HOST,default=0.0.0.0\"`\n")

			if selectedDB != "none" && selectedDB != "" {
				structFields.WriteString(fmt.Sprintf("	DatabaseURL string `env:\"DATABASE_URL,default=%s\"`\n", defaultDBURL))
				switch selectedDB {
				case "sqlite":
					driverMethods.WriteString(`// DBDriver returns the configured database driver provider.
func (s *Settings) DBDriver() database.Driver {
	return sqlite.Config{
		DSN: s.DatabaseURL,
	}
}

`)
				case "postgres":
					driverMethods.WriteString(`// DBDriver returns the configured database driver provider.
func (s *Settings) DBDriver() database.Driver {
	return postgres.Config{
		DSN: s.DatabaseURL,
	}
}

`)
				case "mysql":
					driverMethods.WriteString(`// DBDriver returns the configured database driver provider.
func (s *Settings) DBDriver() database.Driver {
	return mysql.Config{
		DSN: s.DatabaseURL,
	}
}

`)
				}
			} else {
				driverMethods.WriteString(`// DBDriver returns nil when no database is configured.
func (s *Settings) DBDriver() database.Driver {
	return nil
}

`)
			}

			driverMethods.WriteString(`// CacheDriver returns the configured cache driver provider.
func (s *Settings) CacheDriver() cache.Driver {
	return memcache.Config{
		CleanupInterval: 1 * time.Minute,
	}
}

// StorageDriver returns the configured file storage driver provider.
func (s *Settings) StorageDriver() storage.Driver {
	return localfs.Config{
		RootDir: "storage/uploads",
		BaseURL: "/storage",
	}
}

// EventDriver returns the configured event bus driver provider.
func (s *Settings) EventDriver() events.Driver {
	return inprocess.Config{
		BufferSize: 1024,
	}
}
`)

			dbImport := ""
			switch selectedDB {
			case "sqlite":
				dbImport = "\t\"github.com/ishubhamsingh2e/bourbon/adapters/sqlite\"\n"
			case "postgres":
				dbImport = "\t\"github.com/ishubhamsingh2e/bourbon/adapters/postgres\"\n"
			case "mysql":
				dbImport = "\t\"github.com/ishubhamsingh2e/bourbon/adapters/mysql\"\n"
			}

			settingsTmpl := fmt.Sprintf(`package config

import (
	"strconv"
	"time"

	"github.com/ishubhamsingh2e/bourbon/framework/cache"
	"github.com/ishubhamsingh2e/bourbon/framework/cache/memcache"
	"github.com/ishubhamsingh2e/bourbon/framework/config"
%s	"github.com/ishubhamsingh2e/bourbon/framework/database"
	"github.com/ishubhamsingh2e/bourbon/framework/events"
	"github.com/ishubhamsingh2e/bourbon/framework/events/inprocess"
	"github.com/ishubhamsingh2e/bourbon/framework/storage"
	"github.com/ishubhamsingh2e/bourbon/framework/storage/localfs"
)

// Settings represents the strongly-typed application configuration.
// Values load from OS environment variables, .env defaults, and struct tags.
type Settings struct {
%s}

// Load populates Settings from OS env, .env, and struct tag defaults.
func Load() *Settings {
	var s Settings
	_ = config.LoadEnv(&s, ".env")
	return &s
}

// Addr returns the host:port listen address.
func (s *Settings) Addr() string {
	return s.Host + ":" + strconv.Itoa(s.Port)
}

%s`, dbImport, structFields.String(), driverMethods.String())

			settingsCode, err := eng.RenderGo(settingsTmpl, nil)
			if err != nil {
				return fmt.Errorf("failed rendering config/settings.go: %w", err)
			}
			_ = os.WriteFile(filepath.Join(cfgDir, "settings.go"), settingsCode, 0644)

			// 9. Scaffold internal/platform/container.go
			platDir := filepath.Join(targetDir, "internal", "platform")
			_ = os.MkdirAll(platDir, 0755)

			platTmpl := `package platform

import (
	"fmt"

	"github.com/ishubhamsingh2e/bourbon/framework/cache"
	"github.com/ishubhamsingh2e/bourbon/framework/database"
	"github.com/ishubhamsingh2e/bourbon/framework/events"
	"github.com/ishubhamsingh2e/bourbon/framework/mail/devmail"
	"github.com/ishubhamsingh2e/bourbon/framework/observability"
	"github.com/ishubhamsingh2e/bourbon/framework/storage"
	"{{.Module}}/config"
)

// Container manages all technical infrastructure adapters and connection pools.
type Container struct {
	DB      database.DB
	Cache   cache.Cache
	Bus     events.Bus
	Mailer  *devmail.Mailer
	Metrics *observability.MetricsCollector
	Storage storage.Storage
}

// NewContainer initializes infrastructure adapters according to application settings.
func NewContainer(cfg *config.Settings) (*Container, error) {
	var db database.DB
	if driver := cfg.DBDriver(); driver != nil {
		var err error
		db, err = driver.Open()
		if err != nil {
			return nil, fmt.Errorf("failed opening database: %w", err)
		}
	}

	var ca cache.Cache
	if driver := cfg.CacheDriver(); driver != nil {
		var err error
		ca, err = driver.Open()
		if err != nil {
			return nil, fmt.Errorf("failed opening cache: %w", err)
		}
	}

	var st storage.Storage
	if driver := cfg.StorageDriver(); driver != nil {
		var err error
		st, err = driver.Open()
		if err != nil {
			return nil, fmt.Errorf("failed opening storage: %w", err)
		}
	}

	var bus events.Bus
	if driver := cfg.EventDriver(); driver != nil {
		var err error
		bus, err = driver.Open()
		if err != nil {
			return nil, fmt.Errorf("failed opening event bus: %w", err)
		}
	}

	mailer := devmail.New()
	metrics := observability.NewMetricsCollector()

	return &Container{
		DB:      db,
		Cache:   ca,
		Bus:     bus,
		Mailer:  mailer,
		Metrics: metrics,
		Storage: st,
	}, nil
}
`
			platBytes, _ := eng.RenderGo(platTmpl, map[string]string{"Module": module})
			_ = os.WriteFile(filepath.Join(platDir, "container.go"), platBytes, 0644)

			// 10. Scaffold internal/modules/system/routes.go
			sysDir := filepath.Join(targetDir, "internal", "modules", "system")
			_ = os.MkdirAll(sysDir, 0755)

			sysTmpl := `package system

import (
	"net/http"
	"time"

	"github.com/ishubhamsingh2e/bourbon/framework/core"
	"github.com/ishubhamsingh2e/bourbon/framework/router"
	"{{.Module}}/config"
	"{{.Module}}/internal/platform"
)

// RegisterRoutes mounts all system and diagnostics endpoints.
func RegisterRoutes(r router.Router[core.HandlerFunc], cfg *config.Settings, plat *platform.Container) {
	r.Get("/healthz", func(c *core.Context) error {
		return c.JSON(http.StatusOK, map[string]any{
			"status":  "healthy",
			"service": cfg.AppName,
			"env":     cfg.Environment,
			"time":    time.Now().Format(time.RFC3339),
		})
	})

	r.Get("/readyz", func(c *core.Context) error {
		return c.JSON(http.StatusOK, map[string]string{"status": "ready"})
	})

	if plat.Metrics != nil {
		r.Get("/metrics", core.WrapHTTP(http.HandlerFunc(plat.Metrics.ServeHTTP)))
	}
}
`
			sysBytes, _ := eng.RenderGo(sysTmpl, map[string]string{"Module": module})
			_ = os.WriteFile(filepath.Join(sysDir, "routes.go"), sysBytes, 0644)

			// 11. Write main.go (Clean Entrypoint with Enterprise Layout)
			var mainGoTmpl string
			if selectedStructure == "feature" {
				mainGoTmpl = `package main

import (
	"context"
	"log/slog"
	"os"
	"time"

	"github.com/ishubhamsingh2e/bourbon/framework/core"
	"github.com/ishubhamsingh2e/bourbon/framework/router"
	"{{.Module}}/config"
	"{{.Module}}/internal/modules/system"
	"{{.Module}}/internal/modules/users"
	"{{.Module}}/internal/platform"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	cfg := config.Load()

	plat, err := platform.NewContainer(cfg)
	if err != nil {
		log.Error("failed initializing platform", "err", err)
		os.Exit(1)
	}

	userRepo := users.NewRepository(plat.DB)
	userService := users.NewService(userRepo)

	application := router.NewApp(
		core.WithAddr(cfg.Addr()),
		core.WithStandardErrors(log),
	)

	application.Use(router.Defaults(log)...)
	if plat.DB != nil {
		application.Use(router.WithDB(plat.DB))
	}
	application.Use(router.Timeout(30 * time.Second))
	if plat.Metrics != nil {
		application.Use(plat.Metrics.Middleware())
	}

	system.RegisterRoutes(application.Router(), cfg, plat)
	users.RegisterRoutes(application.Router(), userService)

	log.Info("starting server", "app", cfg.AppName, "addr", cfg.Addr())
	if err := application.Run(context.Background()); err != nil {
		log.Error("server terminated", "err", err)
		os.Exit(1)
	}
}
`
			} else {
				mainGoTmpl = `package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"

	"github.com/ishubhamsingh2e/bourbon/framework/core"
	"github.com/ishubhamsingh2e/bourbon/framework/router"
	"{{.Module}}/config"
	"{{.Module}}/controllers"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	cfg := config.Load()

	application := router.NewApp(
		core.WithAddr(cfg.Addr()),
		core.WithStandardErrors(log),
	)

	application.Use(router.Defaults(log)...)

	application.Router().Get("/healthz", func(c *core.Context) error {
		return c.JSON(http.StatusOK, map[string]any{
			"status":  "healthy",
			"service": cfg.AppName,
			"env":     cfg.Environment,
		})
	})
	application.Router().Get("/readyz", func(c *core.Context) error {
		return c.JSON(http.StatusOK, map[string]string{"status": "ready"})
	})

	usersCtrl := controllers.NewUsersController()
	application.Router().Route("/users", func(g router.Router[core.HandlerFunc]) {
		g.Get("/", usersCtrl.Index)
		g.Post("/", usersCtrl.Create)
		g.Get("/{id}", usersCtrl.Show)
	})

	log.Info("starting server", "app", cfg.AppName, "addr", cfg.Addr())
	if err := application.Run(context.Background()); err != nil {
		log.Error("server terminated", "err", err)
		os.Exit(1)
	}
}
`
			}

			mainGoBytes, err := eng.RenderGo(mainGoTmpl, map[string]string{
				"Module": module,
			})
			if err != nil {
				return fmt.Errorf("failed rendering main.go: %w", err)
			}
			if err := os.WriteFile(filepath.Join(targetDir, "main.go"), mainGoBytes, 0644); err != nil {
				return fmt.Errorf("failed writing main.go: %w", err)
			}

			// 12. Write main_test.go
			var testGoTmpl string
			if selectedStructure == "feature" {
				testGoTmpl = `package main

import (
	"net/http"
	"strings"
	"testing"

	"github.com/ishubhamsingh2e/bourbon/framework/core"
	"github.com/valyala/fasthttp"
	"{{.Module}}/config"
	"{{.Module}}/internal/modules/system"
	"{{.Module}}/internal/modules/users"
	"{{.Module}}/internal/platform"
)

func setupTestApp() *core.App {
	cfg := config.Load()
	plat, _ := platform.NewContainer(cfg)
	userRepo := users.NewRepository(plat.DB)
	userService := users.NewService(userRepo)

	application := core.New()
	system.RegisterRoutes(application.Router(), cfg, plat)
	users.RegisterRoutes(application.Router(), userService)
	return application
}

func TestHealthEndpoint(t *testing.T) {
	application := setupTestApp()
	var ctx fasthttp.RequestCtx
	ctx.Request.Header.SetMethod(http.MethodGet)
	ctx.Request.SetRequestURI("/healthz")
	application.ServeFastHTTP(&ctx)

	if ctx.Response.StatusCode() != http.StatusOK {
		t.Errorf("expected 200 OK, got: %d", ctx.Response.StatusCode())
	}
	if !strings.Contains(string(ctx.Response.Body()), "healthy") {
		t.Errorf("expected body to contain 'healthy', got: %s", string(ctx.Response.Body()))
	}
}

func TestUsersEndpoint(t *testing.T) {
	application := setupTestApp()
	var ctx fasthttp.RequestCtx
	ctx.Request.Header.SetMethod(http.MethodGet)
	ctx.Request.SetRequestURI("/users")
	application.ServeFastHTTP(&ctx)

	if ctx.Response.StatusCode() != http.StatusOK {
		t.Errorf("expected 200 OK, got: %d", ctx.Response.StatusCode())
	}
	if !strings.Contains(string(ctx.Response.Body()), "users") {
		t.Errorf("expected body to contain 'users', got: %s", string(ctx.Response.Body()))
	}
}
`
			} else {
				testGoTmpl = `package main

import (
	"net/http"
	"strings"
	"testing"

	"github.com/ishubhamsingh2e/bourbon/framework/core"
	"github.com/ishubhamsingh2e/bourbon/framework/router"
	"github.com/valyala/fasthttp"
	"{{.Module}}/controllers"
)

func setupTestApp() *core.App {
	application := core.New()

	application.Router().Get("/healthz", func(c *core.Context) error {
		return c.JSON(http.StatusOK, map[string]string{"status": "healthy"})
	})

	usersCtrl := controllers.NewUsersController()
	application.Router().Route("/users", func(g router.Router[core.HandlerFunc]) {
		g.Get("/", usersCtrl.Index)
		g.Post("/", usersCtrl.Create)
		g.Get("/{id}", usersCtrl.Show)
	})
	return application
}

func TestHealthEndpoint(t *testing.T) {
	application := setupTestApp()
	var ctx fasthttp.RequestCtx
	ctx.Request.Header.SetMethod(http.MethodGet)
	ctx.Request.SetRequestURI("/healthz")
	application.Router().ServeFastHTTP(&ctx)

	if ctx.Response.StatusCode() != http.StatusOK {
		t.Errorf("expected 200 OK, got: %d", ctx.Response.StatusCode())
	}
	if !strings.Contains(string(ctx.Response.Body()), "healthy") {
		t.Errorf("expected body to contain 'healthy', got: %s", string(ctx.Response.Body()))
	}
}

func TestUsersEndpoint(t *testing.T) {
	application := setupTestApp()
	var ctx fasthttp.RequestCtx
	ctx.Request.Header.SetMethod(http.MethodGet)
	ctx.Request.SetRequestURI("/users")
	application.Router().ServeFastHTTP(&ctx)

	if ctx.Response.StatusCode() != http.StatusOK {
		t.Errorf("expected 200 OK, got: %d", ctx.Response.StatusCode())
	}
	if !strings.Contains(string(ctx.Response.Body()), "users") {
		t.Errorf("expected body to contain 'users', got: %s", string(ctx.Response.Body()))
	}
}
`
			}

			testGoBytes, err := eng.RenderGo(testGoTmpl, map[string]string{
				"Module": module,
			})
			if err == nil {
				_ = os.WriteFile(filepath.Join(targetDir, "main_test.go"), testGoBytes, 0644)
			}

			// 13. Initial Feature/Layered Scaffolding
			if selectedStructure == "feature" {
				userDir := filepath.Join(targetDir, "internal", "modules", "users")
				_ = os.MkdirAll(userDir, 0755)

				ctrlCode, _ := eng.RenderGo(`package users

import (
	"net/http"

	"github.com/ishubhamsingh2e/bourbon/framework/core"
)

type Controller struct {
	service *Service
}

func NewController(s *Service) *Controller {
	return &Controller{service: s}
}

func (ctrl *Controller) Index(c *core.Context) error {
	items, err := ctrl.service.List(c.Context())
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, map[string]any{"users": items})
}

func (ctrl *Controller) Show(c *core.Context) error {
	item, err := ctrl.service.GetByID(c.Context(), c.Param("id"))
	if err != nil {
		return core.NotFound("user not found", err)
	}
	return c.JSON(http.StatusOK, item)
}

func (ctrl *Controller) Create(c *core.Context) error {
	var u User
	if err := c.BindJSON(&u); err != nil {
		return err
	}
	if err := ctrl.service.Create(c.Context(), &u); err != nil {
		return core.BadRequest(err.Error(), err)
	}
	return c.JSON(http.StatusCreated, u)
}
`, nil)
				_ = os.WriteFile(filepath.Join(userDir, "controller.go"), ctrlCode, 0644)

				srvCode, _ := eng.RenderGo(`package users

import (
	"context"
	"fmt"
	"time"
)

type Service struct {
	repo Repository
}

func NewService(repo Repository) *Service {
	return &Service{repo: repo}
}

func (s *Service) GetByID(ctx context.Context, id string) (*User, error) {
	return s.repo.FindByID(ctx, id)
}

func (s *Service) List(ctx context.Context) ([]*User, error) {
	return s.repo.List(ctx)
}

func (s *Service) Create(ctx context.Context, u *User) error {
	if u.Email == "" {
		return fmt.Errorf("email is required")
	}
	if u.ID == "" {
		u.ID = fmt.Sprintf("%d", time.Now().UnixNano())
	}
	u.CreatedAt = time.Now()
	u.UpdatedAt = time.Now()
	return s.repo.Create(ctx, u)
}
`, nil)
				_ = os.WriteFile(filepath.Join(userDir, "service.go"), srvCode, 0644)

				repoCode, _ := eng.RenderGo(`package users

import (
	"context"
	"time"

	"github.com/ishubhamsingh2e/bourbon/framework/database"
	"github.com/ishubhamsingh2e/bourbon/framework/repository"
)

type Repository interface {
	FindByID(ctx context.Context, id string) (*User, error)
	Create(ctx context.Context, u *User) error
	List(ctx context.Context) ([]*User, error)
}

type sqlRepository struct {
	*repository.SQLStore[User, string]
}

func NewRepository(db database.DB) Repository {
	var store *repository.SQLStore[User, string]
	if db != nil {
		store, _ = repository.NewSQLStore[User, string](db, nil)
	}
	return &sqlRepository{SQLStore: store}
}

func (r *sqlRepository) FindByID(ctx context.Context, id string) (*User, error) {
	if r.SQLStore != nil {
		if u, err := r.SQLStore.FindByID(ctx, id); err == nil {
			return u, nil
		}
	}
	return &User{ID: id, Email: "user@example.com", Name: "Demo User", CreatedAt: time.Now()}, nil
}

func (r *sqlRepository) Create(ctx context.Context, u *User) error {
	if r.SQLStore == nil {
		return nil
	}
	return r.SQLStore.Create(ctx, u)
}

func (r *sqlRepository) List(ctx context.Context) ([]*User, error) {
	if r.SQLStore != nil {
		if rows, err := r.SQLStore.FindAll(ctx); err == nil && len(rows) > 0 {
			out := make([]*User, len(rows))
			for i := range rows {
				out[i] = &rows[i]
			}
			return out, nil
		}
	}
	return []*User{
		{ID: "1", Email: "admin@bourbon.dev", Name: "Admin User", CreatedAt: time.Now()},
	}, nil
}
`, nil)
				_ = os.WriteFile(filepath.Join(userDir, "repository.go"), repoCode, 0644)

				modelCode, _ := eng.RenderGo(`package users

import "time"

type User struct {
	ID        string    `+"`json:\"id\" db:\"id,primary\"`"+`
	Email     string    `+"`json:\"email\" db:\"email\"`"+`
	Name      string    `+"`json:\"name\" db:\"name\"`"+`
	CreatedAt time.Time `+"`json:\"created_at\" db:\"created_at\"`"+`
	UpdatedAt time.Time `+"`json:\"updated_at\" db:\"updated_at\"`"+`
}

func (User) TableName() string {
	return "users"
}
`, nil)
				_ = os.WriteFile(filepath.Join(userDir, "model.go"), modelCode, 0644)

				routesCode, _ := eng.RenderGo(`package users

import (
	"github.com/ishubhamsingh2e/bourbon/framework/core"
	"github.com/ishubhamsingh2e/bourbon/framework/router"
)

// RegisterRoutes mounts all user feature endpoints on the provided router.
func RegisterRoutes(r router.Router[core.HandlerFunc], service *Service) {
	ctrl := NewController(service)

	r.Route("/users", func(g router.Router[core.HandlerFunc]) {
		g.Get("/", ctrl.Index)
		g.Post("/", ctrl.Create)
		g.Get("/{id}", ctrl.Show)
	})
}
`, nil)
				_ = os.WriteFile(filepath.Join(userDir, "routes.go"), routesCode, 0644)
			} else {
				ctrlDir := filepath.Join(targetDir, "controllers")
				_ = os.MkdirAll(ctrlDir, 0755)

				ctrlCode, _ := eng.RenderGo(`package controllers

import (
	"net/http"

	"github.com/ishubhamsingh2e/bourbon/framework/core"
)

type UsersController struct{}

func NewUsersController() *UsersController {
	return &UsersController{}
}

func (ctrl *UsersController) Index(c *core.Context) error {
	return c.JSON(http.StatusOK, map[string]any{
		"users": []map[string]string{
			{"id": "1", "name": "Bourbon Developer"},
		},
	})
}

func (ctrl *UsersController) Show(c *core.Context) error {
	return c.JSON(http.StatusOK, map[string]string{
		"id":   c.Param("id"),
		"name": "Bourbon Developer",
	})
}

func (ctrl *UsersController) Create(c *core.Context) error {
	var body map[string]any
	if err := c.BindJSON(&body); err != nil {
		return err
	}
	return c.JSON(http.StatusCreated, map[string]any{
		"status": "created",
		"user":   body,
	})
}
`, nil)
				_ = os.WriteFile(filepath.Join(ctrlDir, "users_controller.go"), ctrlCode, 0644)
			}

			// 13. Write db/migrations/20260819000000_create_users_table.go
			migDir := filepath.Join(targetDir, "db", "migrations")
			_ = os.MkdirAll(migDir, 0755)
			migGoTmpl := `package migrations

import (
	"context"

	"github.com/ishubhamsingh2e/bourbon/framework/database/migrator"
	"github.com/ishubhamsingh2e/bourbon/framework/database/schema"
)

func init() {
	migrator.RegisterGo(migrator.GoMigration{
		Version: 20260819000000,
		Name:    "create_users_table",
		Up: func(ctx context.Context) error {
			return schema.Create(ctx, "users", func(t *schema.Blueprint) {
				t.ID()
				t.String("email").NotNull().Unique()
				t.String("name").NotNull()
				t.Timestamps()
			})
		},
		Down: func(ctx context.Context) error {
			return schema.DropIfExists(ctx, "users")
		},
	})
}
`
			migGoBytes, _ := eng.RenderGo(migGoTmpl, nil)
			_ = os.WriteFile(filepath.Join(migDir, "20260819000000_create_users_table.go"), migGoBytes, 0644)

			// 14. Write cmd/migrate/main.go if database is configured
			if selectedDB != "none" && selectedDB != "" {
				migCmdDir := filepath.Join(targetDir, "cmd", "migrate")
				_ = os.MkdirAll(migCmdDir, 0755)
				migCmdTmpl := `package main

import (
	"context"
	"log"
	"os"

	"{{.Module}}/config"
	_ "{{.Module}}/db/migrations"

	"github.com/ishubhamsingh2e/bourbon/framework/database/migrator"
)

func main() {
	cfg := config.Load()
	driver := cfg.DBDriver()
	if driver == nil {
		log.Fatal("migrator: no database driver configured in config.Settings")
	}

	db, err := driver.Open()
	if err != nil {
		log.Fatalf("migrator: failed opening database: %v", err)
	}
	defer db.Close()

	if err := migrator.RunGoCLI(context.Background(), db, nil, os.Stdout, os.Args[1:]...); err != nil {
		log.Fatal(err)
	}
}
`
				migCode, _ := eng.RenderGo(migCmdTmpl, map[string]string{"Module": module})
				_ = os.WriteFile(filepath.Join(migCmdDir, "main.go"), migCode, 0644)
			}

			// 15. Optional Go workspace (go.work)
			if workspace {
				if _, wErr := ensureGoWorkspace(targetDir, "."); wErr != nil {
					return wErr
				}
			}

			// 16. Run go mod tidy in target directory
			tidyCmd := exec.Command("go", "mod", "tidy")
			tidyCmd.Dir = targetDir
			_ = tidyCmd.Run()

			cmd.Printf("Created Bourbon project '%s' (%s profile, %s structure) in ./%s\n", projectName, selectedProfile, selectedStructure, targetDir)
			cmd.Printf("To get started:\n  cd %s\n  bourbon db migrate\n  bourbon app dev\n", targetDir)
			return nil
		},
	}

	newCmd.Flags().StringVar(&profile, "profile", "", "Application profile (fullstack, api, web, worker)")
	newCmd.Flags().StringVar(&kind, "kind", "", "Application kind (rest, spa, graphql, ssr, micro)")
	newCmd.Flags().StringVar(&structure, "structure", "", "Architecture structure (feature, layered, hexagonal, minimal)")
	newCmd.Flags().StringVar(&db, "db", "", "Database backend (postgres, sqlite, mysql, none)")
	newCmd.Flags().StringVar(&cache, "cache", "", "Cache backend (memory, none)")
	newCmd.Flags().StringVar(&auth, "auth", "", "Authentication strategy (session, jwt, none)")
	newCmd.Flags().StringVar(&module, "module", "", "Go module name (defaults to project name)")
	newCmd.Flags().BoolVar(&useDefaults, "defaults", false, "Use remembered developer defaults without displaying interactive prompts")
	newCmd.Flags().BoolVar(&noRemember, "no-remember", false, "Do not remember or update choices from this project creation")
	newCmd.Flags().BoolVarP(&interactive, "interactive", "i", false, "Prompt interactively for project configuration")
	newCmd.Flags().BoolVarP(&workspace, "workspace", "w", false, "Create a Go workspace (go.work) at project root")

	_ = newCmd.RegisterFlagCompletionFunc("profile", completeFrom("fullstack", "api", "web", "worker"))
	_ = newCmd.RegisterFlagCompletionFunc("structure", completeFrom("feature", "layered", "hexagonal", "minimal"))
	_ = newCmd.RegisterFlagCompletionFunc("db", completeFrom("sqlite", "postgres", "mysql", "none"))
	_ = newCmd.RegisterFlagCompletionFunc("cache", completeFrom("memory", "none"))
	_ = newCmd.RegisterFlagCompletionFunc("auth", completeFrom("jwt", "session", "none"))

	return newCmd
}

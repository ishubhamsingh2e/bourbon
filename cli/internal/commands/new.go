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

			if err := os.MkdirAll(targetDir, 0755); err != nil {
				return fmt.Errorf("failed creating directory '%s': %w", targetDir, err)
			}

			eng := generator.New()

			manifest := config.DefaultManifest(projectName, module, selectedProfile, selectedStructure)
			if err := os.WriteFile(filepath.Join(targetDir, "bourbon.yaml"), []byte(manifest.FormatYAML()), 0644); err != nil {
				return fmt.Errorf("failed writing bourbon.yaml: %w", err)
			}

			defaultDBURL := ""
			switch selectedDB {
			case "sqlite":
				defaultDBURL = "file:storage.db?cache=shared&mode=rwc"
			case "postgres":
				defaultDBURL = fmt.Sprintf("postgres://postgres:postgres@localhost:5432/%s_dev?sslmode=disable", eng.RenderString("snake", projectName))
			case "mysql":
				defaultDBURL = fmt.Sprintf("root:root@tcp(localhost:3306)/%s_dev?parseTime=true", eng.RenderString("snake", projectName))
			}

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

			goModContent := fmt.Sprintf("module %s\n\ngo 1.26.0\n\nrequire (\n\tgithub.com/ishubhamsingh2e/bourbon/framework v%s\n\tgithub.com/ishubhamsingh2e/bourbon/adapters/stdlib v%s\n", module, Version, Version)
			if selectedDB == "sqlite" || selectedDB == "postgres" || selectedDB == "mysql" {
				goModContent += fmt.Sprintf("\tgithub.com/ishubhamsingh2e/bourbon/adapters/%s v%s\n", selectedDB, Version)
			}
			goModContent += ")\n"
			// ponytail: explicit BOURBON_ROOT opt-in only; auto-detecting local clones leaks machine-specific replace directives
			if root := os.Getenv("BOURBON_ROOT"); root != "" {
				if absRoot, err := filepath.Abs(root); err == nil {
					goModContent += fmt.Sprintf("\nreplace github.com/ishubhamsingh2e/bourbon/framework => %s\n", filepath.Join(absRoot, "framework"))
					goModContent += fmt.Sprintf("replace github.com/ishubhamsingh2e/bourbon/adapters/stdlib => %s\n", filepath.Join(absRoot, "adapters", "stdlib"))
					if selectedDB == "sqlite" || selectedDB == "postgres" || selectedDB == "mysql" {
						goModContent += fmt.Sprintf("replace github.com/ishubhamsingh2e/bourbon/adapters/%s => %s\n", selectedDB, filepath.Join(absRoot, "adapters", selectedDB))
					}
				}
			}

			if err := os.WriteFile(filepath.Join(targetDir, "go.mod"), []byte(goModContent), 0644); err != nil {
				return fmt.Errorf("failed writing go.mod: %w", err)
			}

			cfgDir := filepath.Join(targetDir, "config")
			if err := os.MkdirAll(cfgDir, 0755); err != nil {
				return err
			}

			var structFields strings.Builder

			structFields.WriteString(fmt.Sprintf("	AppName     string `env:\"APP_NAME,default=%s\"`\n", projectName))
			structFields.WriteString("	Environment string `env:\"APP_ENV,default=development\"`\n")
			structFields.WriteString("	Port        int    `env:\"PORT,default=8080\"`\n")
			structFields.WriteString("	Host        string `env:\"HOST,default=0.0.0.0\"`\n")
			structFields.WriteString("	StorageDir  string `env:\"STORAGE_DIR,default=storage/uploads\"`\n")

			if selectedDB != "none" && selectedDB != "" {
				structFields.WriteString(fmt.Sprintf("	DatabaseURL string `env:\"DATABASE_URL,default=%s\"`\n", defaultDBURL))
			}

			dbImport := ""
			dbWire := ""
			dbOpenMig := ""
			switch selectedDB {
			case "sqlite":
				dbImport = "\t\"github.com/ishubhamsingh2e/bourbon/adapters/sqlite\"\n"
				dbWire = `	db, err = core.OpenTracked(closers, sqlite.Config{DSN: cfg.DatabaseURL})
	if err != nil {
		_ = closers.Close(context.Background())
		return nil, nil, fmt.Errorf("open sqlite: %w", err)
	}
`
				dbOpenMig = `db, err := sqlite.Open(sqlite.Config{DSN: cfg.DatabaseURL})`
			case "postgres":
				dbImport = "\t\"github.com/ishubhamsingh2e/bourbon/adapters/postgres\"\n"
				dbWire = `	db, err = core.OpenTracked(closers, postgres.Config{DSN: cfg.DatabaseURL})
	if err != nil {
		_ = closers.Close(context.Background())
		return nil, nil, fmt.Errorf("open postgres: %w", err)
	}
`
				dbOpenMig = `db, err := postgres.Open(postgres.Config{DSN: cfg.DatabaseURL})`
			case "mysql":
				dbImport = "\t\"github.com/ishubhamsingh2e/bourbon/adapters/mysql\"\n"
				dbWire = `	db, err = core.OpenTracked(closers, mysql.Config{DSN: cfg.DatabaseURL})
	if err != nil {
		_ = closers.Close(context.Background())
		return nil, nil, fmt.Errorf("open mysql: %w", err)
	}
`
				dbOpenMig = `db, err := mysql.Open(mysql.Config{DSN: cfg.DatabaseURL})`
			}

			settingsTmpl := fmt.Sprintf(`package config

import (
	"strconv"

	"github.com/ishubhamsingh2e/bourbon/framework/config"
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

// IsDev reports whether the application is running in development mode.
func (s *Settings) IsDev() bool {
	return s.Environment == "development"
}
`, structFields.String())

			settingsCode, err := eng.RenderGo(settingsTmpl, nil)
			if err != nil {
				return fmt.Errorf("failed rendering config/settings.go: %w", err)
			}
			_ = os.WriteFile(filepath.Join(cfgDir, "settings.go"), settingsCode, 0644)

			sysDir := filepath.Join(targetDir, "internal", "modules", "system")
			_ = os.MkdirAll(sysDir, 0755)

			sysTmpl := `package system

import (
	"net/http"
	"time"

	"github.com/ishubhamsingh2e/bourbon/framework/core"
	"github.com/ishubhamsingh2e/bourbon/framework/observability"
	"github.com/ishubhamsingh2e/bourbon/framework/router"
	"{{.Module}}/config"
)

// RegisterRoutes mounts all system and diagnostics endpoints.
func RegisterRoutes(r router.Router[core.HandlerFunc], cfg *config.Settings, metrics *observability.MetricsCollector) {
	r.Handle("/healthz", func(c *core.Context) error {
		return c.JSON(http.StatusOK, map[string]any{
			"status":  "healthy",
			"service": cfg.AppName,
			"env":     cfg.Environment,
			"time":    time.Now().Format(time.RFC3339),
		})
	})

	r.Handle("/readyz", func(c *core.Context) error {
		return c.JSON(http.StatusOK, map[string]string{"status": "ready"})
	})

	if metrics != nil {
		r.Handle("/metrics", core.WrapHTTP(http.HandlerFunc(metrics.ServeHTTP)))
	}
}
`
			sysBytes, _ := eng.RenderGo(sysTmpl, map[string]string{"Module": module})
			_ = os.WriteFile(filepath.Join(sysDir, "routes.go"), sysBytes, 0644)

			var mainGoTmpl string
			if selectedStructure == "feature" {
				mainGoTmpl = fmt.Sprintf(`package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"time"

%s	"github.com/ishubhamsingh2e/bourbon/adapters/stdlib/storage/localfs"
	"github.com/ishubhamsingh2e/bourbon/framework/core"
	"github.com/ishubhamsingh2e/bourbon/framework/database"
	"github.com/ishubhamsingh2e/bourbon/framework/observability"
	"github.com/ishubhamsingh2e/bourbon/framework/router"
	"{{.Module}}/config"
	"{{.Module}}/internal/modules/system"
	"{{.Module}}/internal/modules/users"
)

// BuildApp opens infrastructure adapters, wires middleware, and mounts module routes.
func BuildApp(cfg *config.Settings, log *slog.Logger) (*core.App, *core.Closers, error) {
	closers := core.NewClosers()
	var db database.DB
	var err error
%s
	st, err := core.OpenTracked(closers, localfs.Config{RootDir: cfg.StorageDir, BaseURL: "/storage"})
	if err != nil {
		_ = closers.Close(context.Background())
		return nil, nil, fmt.Errorf("open localfs: %%w", err)
	}

	metrics := observability.NewMetricsCollector()
	userRepo := users.NewRepository(db)
	userService := users.NewService(userRepo)

	application := router.NewApp(
		core.WithAddr(cfg.Addr()),
		core.WithStorage(st),
		core.WithStandardErrors(log),
	)

	application.Use(router.Defaults(log)...)
	if db != nil {
		application.Use(router.WithDB(db))
	}
	application.Use(
		router.Timeout(30*time.Second),
		metrics.Middleware(),
	)

	system.RegisterRoutes(application.Router(), cfg, metrics)
	users.RegisterRoutes(application.Router(), userService)
	return application, closers, nil
}

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	cfg := config.Load()

	application, closers, err := BuildApp(cfg, log)
	if err != nil {
		log.Error("failed initializing app", "err", err)
		os.Exit(1)
	}
	defer func() { _ = closers.Close(context.Background()) }()

	log.Info("starting server", "app", cfg.AppName, "addr", cfg.Addr())
	if err := application.Run(context.Background()); err != nil {
		log.Error("server terminated", "err", err)
		os.Exit(1)
	}
}
`, dbImport, dbWire)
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

	application.Router().Handle("/healthz", func(c *core.Context) error {
		return c.JSON(http.StatusOK, map[string]any{
			"status":  "healthy",
			"service": cfg.AppName,
			"env":     cfg.Environment,
		})
	})
	application.Router().Handle("/readyz", func(c *core.Context) error {
		return c.JSON(http.StatusOK, map[string]string{"status": "ready"})
	})

	usersCtrl := controllers.NewUsersController()
	application.Router().Prefix("/users", func(g router.Router[core.HandlerFunc]) {
		g.Handle("/", router.Methods(router.MethodHandlers{Get: usersCtrl.Index, Post: usersCtrl.Create}))
		g.Handle("/{id}", router.Methods(router.MethodHandlers{Get: usersCtrl.Show}))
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

			var testGoTmpl string
			if selectedStructure == "feature" {
				testGoTmpl = `package main

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ishubhamsingh2e/bourbon/framework/core"
	"{{.Module}}/config"
)

func setupTestApp(t *testing.T) *core.App {
	t.Helper()
	cfg := config.Load()
	application, closers, err := BuildApp(cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatalf("BuildApp failed: %v", err)
	}
	t.Cleanup(func() { _ = closers.Close(t.Context()) })
	return application
}

func TestHealthEndpoint(t *testing.T) {
	application := setupTestApp(t)
	rec := httptest.NewRecorder()
	application.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))

	if rec.Code != http.StatusOK {
		t.Errorf("expected 200 OK, got: %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "healthy") {
		t.Errorf("expected body to contain 'healthy', got: %s", rec.Body.String())
	}
}

func TestUsersEndpoint(t *testing.T) {
	application := setupTestApp(t)
	rec := httptest.NewRecorder()
	application.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/users", nil))

	if rec.Code != http.StatusOK {
		t.Errorf("expected 200 OK, got: %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "users") {
		t.Errorf("expected body to contain 'users', got: %s", rec.Body.String())
	}
}
`
			} else {
				testGoTmpl = `package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ishubhamsingh2e/bourbon/framework/core"
	"github.com/ishubhamsingh2e/bourbon/framework/router"
	"{{.Module}}/controllers"
)

func setupTestApp() *core.App {
	application := core.New()

	application.Router().Handle("/healthz", func(c *core.Context) error {
		return c.JSON(http.StatusOK, map[string]string{"status": "healthy"})
	})

	usersCtrl := controllers.NewUsersController()
	application.Router().Prefix("/users", func(g router.Router[core.HandlerFunc]) {
		g.Handle("/", router.Methods(router.MethodHandlers{Get: usersCtrl.Index, Post: usersCtrl.Create}))
		g.Handle("/{id}", router.Methods(router.MethodHandlers{Get: usersCtrl.Show}))
	})
	return application
}

func TestHealthEndpoint(t *testing.T) {
	application := setupTestApp()
	rec := httptest.NewRecorder()
	application.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))

	if rec.Code != http.StatusOK {
		t.Errorf("expected 200 OK, got: %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "healthy") {
		t.Errorf("expected body to contain 'healthy', got: %s", rec.Body.String())
	}
}

func TestUsersEndpoint(t *testing.T) {
	application := setupTestApp()
	rec := httptest.NewRecorder()
	application.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/users", nil))

	if rec.Code != http.StatusOK {
		t.Errorf("expected 200 OK, got: %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "users") {
		t.Errorf("expected body to contain 'users', got: %s", rec.Body.String())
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

	r.Prefix("/users", func(g router.Router[core.HandlerFunc]) {
		g.Handle("/", router.Methods(router.MethodHandlers{Get: ctrl.Index, Post: ctrl.Create}))
		g.Handle("/{id}", router.Methods(router.MethodHandlers{Get: ctrl.Show}))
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

			if selectedDB != "none" && selectedDB != "" {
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

				migCmdDir := filepath.Join(targetDir, "cmd", "migrate")
				_ = os.MkdirAll(migCmdDir, 0755)
				migCmdTmpl := fmt.Sprintf(`package main

import (
	"context"
	"log"
	"os"

	"{{.Module}}/config"
	_ "{{.Module}}/db/migrations"

%s	"github.com/ishubhamsingh2e/bourbon/framework/database/migrator"
)

func main() {
	cfg := config.Load()
	%s
	if err != nil {
		log.Fatalf("migrator: open database failed: %%v", err)
	}
	defer func() { _ = db.Close() }()

	if err := migrator.RunGoCLI(context.Background(), db, nil, os.Stdout, os.Args[1:]...); err != nil {
		log.Fatal(err)
	}
}
`, dbImport, dbOpenMig)
				migCode, _ := eng.RenderGo(migCmdTmpl, map[string]string{"Module": module})
				_ = os.WriteFile(filepath.Join(migCmdDir, "main.go"), migCode, 0644)
			}

			if workspace {
				if _, wErr := ensureGoWorkspace(targetDir, "."); wErr != nil {
					return wErr
				}
			}

			tidyCmd := exec.Command("go", "mod", "tidy")
			tidyCmd.Dir = targetDir
			if tidyErr := tidyCmd.Run(); tidyErr != nil {
				if root := os.Getenv("BOURBON_ROOT"); root != "" {
					if absRoot, err := filepath.Abs(root); err == nil {
						modPaths := []string{
							filepath.Join(absRoot, "framework", "go.mod"),
							filepath.Join(absRoot, "adapters", "stdlib", "go.mod"),
						}
						seedLocalGoSum(targetDir, filepath.Join(absRoot, "framework", "go.sum"))
						seedLocalGoSum(targetDir, filepath.Join(absRoot, "adapters", "stdlib", "go.sum"))
						if selectedDB == "sqlite" || selectedDB == "postgres" || selectedDB == "mysql" {
							seedLocalGoSum(targetDir, filepath.Join(absRoot, "adapters", selectedDB, "go.sum"))
							modPaths = append(modPaths, filepath.Join(absRoot, "adapters", selectedDB, "go.mod"))
						}
						seedLocalGoModIndirects(targetDir, modPaths...)
					}
				}
			}

			cmd.Printf("Created Bourbon project '%s' (%s profile, %s structure) in ./%s\n", projectName, selectedProfile, selectedStructure, targetDir)
			if selectedDB != "none" && selectedDB != "" {
				cmd.Printf("To get started:\n  cd %s\n  bourbon db migrate\n  bourbon app dev\n", targetDir)
			} else {
				cmd.Printf("To get started:\n  cd %s\n  bourbon app dev\n", targetDir)
			}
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

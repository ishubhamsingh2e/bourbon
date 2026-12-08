package main

import (
	"context"
	"embed"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"time"

	"ecommerce/config"
	"ecommerce/db/seeds"
	"ecommerce/internal/modules/store"

	"github.com/ishubhamsingh2e/bourbon/adapters/sqlite"
	"github.com/ishubhamsingh2e/bourbon/adapters/stdlib/auth/guards/bruteforce"
	authmem "github.com/ishubhamsingh2e/bourbon/adapters/stdlib/auth/mem"
	authsession "github.com/ishubhamsingh2e/bourbon/adapters/stdlib/auth/providers/session"
	"github.com/ishubhamsingh2e/bourbon/adapters/stdlib/cache/memcache"
	"github.com/ishubhamsingh2e/bourbon/adapters/stdlib/session/memstore"
	"github.com/ishubhamsingh2e/bourbon/adapters/stdlib/storage/localfs"
	"github.com/ishubhamsingh2e/bourbon/adapters/stdlib/template"
	"github.com/ishubhamsingh2e/bourbon/framework/auth"
	authbourbon "github.com/ishubhamsingh2e/bourbon/framework/auth/transport/bourbon"
	"github.com/ishubhamsingh2e/bourbon/framework/core"
	"github.com/ishubhamsingh2e/bourbon/framework/database"
	"github.com/ishubhamsingh2e/bourbon/framework/router"
)

//go:embed templates static
var assetsFS embed.FS

type appRuntime struct {
	app     *core.App
	db      database.DB
	auth    *store.Auth
	closers *core.Closers
}

func buildApp(cfg *config.Settings, log *slog.Logger) (*appRuntime, error) {
	closers := core.NewClosers()
	cleanupOnErr := func(err error) (*appRuntime, error) {
		_ = closers.Close(context.Background())
		return nil, err
	}

	db, err := core.OpenTracked(closers, sqlite.Config{DSN: cfg.DBDSN})
	if err != nil {
		return cleanupOnErr(fmt.Errorf("open sqlite: %w", err))
	}

	ca, err := core.OpenTracked(closers, memcache.Config{CleanupInterval: time.Minute})
	if err != nil {
		return cleanupOnErr(fmt.Errorf("open memcache: %w", err))
	}

	localStore, err := localfs.NewWithOptions(cfg.UploadDir, localfs.WithBaseURL("/uploads"))
	if _, err := core.Track(closers, localStore, err); err != nil {
		return cleanupOnErr(fmt.Errorf("open localfs: %w", err))
	}

	sessStore, _ := core.Track(closers, memstore.New(5*time.Minute), nil)

	views, err := template.Open(assetsFS,
		template.WithDir("templates"),
		template.WithExtensions("*.html"),
		template.WithDevMode(cfg.IsDev()),
	)
	if err != nil {
		return cleanupOnErr(err)
	}

	staticFS, err := fs.Sub(assetsFS, "static")
	if err != nil {
		return cleanupOnErr(err)
	}

	events := authmem.NewEventRecorder()
	sessProv := authsession.New(
		authsession.WithStore(authmem.NewSessionStore()),
		authsession.WithTTL(24*time.Hour),
	)
	authMgr := auth.NewManager(
		auth.WithProvider(sessProv),
		auth.WithGuard(bruteforce.New(
			bruteforce.WithMaxAttempts(10),
			bruteforce.WithEventPublisher(events),
		)),
		auth.WithEventPublisher(events),
	)
	authorizer := auth.NewAuthorizer(
		auth.WithStaticRole(auth.Role{
			Name:        "admin",
			Permissions: []auth.Permission{"catalog:*", "orders:read", "admin:view"},
		}),
		auth.WithStaticRole(auth.Role{
			Name:        "customer",
			Permissions: []auth.Permission{"orders:write", "orders:read"},
		}),
	)
	cookieCfg := authbourbon.DefaultCookieConfig("bourbon_auth")
	cookieCfg.AllowInsecureDev = true

	storeAuth := &store.Auth{
		Manager:    authMgr,
		Sessions:   sessProv,
		Authorizer: authorizer,
		Hasher:     auth.NewPasswordHasher(),
		Cookie:     cookieCfg,
	}

	app := router.NewApp(
		core.WithAddr(cfg.Addr()),
		core.WithRenderer(views),
		core.WithStorage(localStore),
		core.WithStandardErrors(log),
	)

	app.Use(
		router.Recovery(log),
		router.Logger(log),
		router.WithDB(db),
		router.Session(sessStore),
	)

	app.Router().Mount("/static", http.FileServerFS(staticFS))
	app.Router().Mount("/uploads", localStore.Handler())
	store.RegisterRoutes(app.Router(), ca, localStore, storeAuth)

	return &appRuntime{
		app:     app,
		db:      db,
		auth:    storeAuth,
		closers: closers,
	}, nil
}

func main() {
	log := slog.New(slog.NewTextHandler(os.Stdout, nil))
	cfg := config.Load()

	rt, err := buildApp(cfg, log)
	if err != nil {
		log.Error("failed building ecommerce app", "err", err)
		os.Exit(1)
	}
	defer func() { _ = rt.closers.Close(context.Background()) }()

	if cfg.SeedOnBoot {
		ctx := database.WithDB(context.Background(), rt.db)
		if err := seeds.SeedStore(ctx, rt.auth.Hasher); err != nil {
			log.Error("seed failed", "err", err)
			os.Exit(1)
		}
	}

	log.Info("ecommerce SSR server listening", "addr", cfg.Addr())
	if err := rt.app.Run(context.Background()); err != nil {
		log.Error("server exited", "err", err)
		os.Exit(1)
	}
}

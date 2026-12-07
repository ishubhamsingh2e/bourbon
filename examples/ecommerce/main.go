package main

import (
	"context"
	"embed"
	"io/fs"
	"log/slog"
	"os"

	"ecommerce/config"
	"ecommerce/db/migrations"
	"ecommerce/db/seeds"
	"ecommerce/internal/modules/store"
	"ecommerce/internal/platform"

	"github.com/ishubhamsingh2e/bourbon/framework/core"
	"github.com/ishubhamsingh2e/bourbon/framework/database"
	"github.com/ishubhamsingh2e/bourbon/framework/database/migrator"
	"github.com/ishubhamsingh2e/bourbon/framework/router"
	"github.com/ishubhamsingh2e/bourbon/framework/template"
)

//go:embed templates static
var assetsFS embed.FS

func buildApp(cfg *config.Settings, plat *platform.Container, log *slog.Logger) (*core.App, error) {
	tmplFS, err := fs.Sub(assetsFS, "templates")
	if err != nil {
		return nil, err
	}
	staticFS, err := fs.Sub(assetsFS, "static")
	if err != nil {
		return nil, err
	}

	views := template.New(tmplFS, "*.html", cfg.AppEnv == "development")
	app := router.NewApp(
		core.WithAddr(cfg.Addr()),
		core.WithLifecycle(plat),
		core.WithRenderer(views),
		core.WithStandardErrors(log),
	)

	app.Use(
		router.Recovery(log),
		router.Logger(log),
		router.WithDB(plat.DB),
		router.Session(plat.SessionStore),
		router.Static(staticFS, router.StaticOptions{Prefix: "/static"}),
		router.Static(os.DirFS(cfg.UploadDir), router.StaticOptions{Prefix: "/uploads"}),
	)

	app.Router().Get("/static/*", func(c *core.Context) error { return c.Text(404, "Not Found") })
	app.Router().Get("/uploads/*", func(c *core.Context) error { return c.Text(404, "Not Found") })

	store.RegisterRoutes(app.Router(), plat)
	return app, nil
}

func main() {
	log := slog.New(slog.NewTextHandler(os.Stdout, nil))
	cfg := config.Load()

	plat, err := platform.NewContainer(cfg)
	if err != nil {
		log.Error("failed initializing ecommerce platform", "err", err)
		os.Exit(1)
	}

	ctx := database.WithDB(context.Background(), plat.DB)
	if err := migrator.NewGoRunner(plat.DB, nil, migrations.All()...).Migrate(ctx); err != nil {
		log.Error("migration failed", "err", err)
		os.Exit(1)
	}
	if cfg.SeedOnBoot {
		if err := seeds.SeedStore(ctx, plat.Hasher); err != nil {
			log.Error("seed failed", "err", err)
			os.Exit(1)
		}
	}

	app, err := buildApp(cfg, plat, log)
	if err != nil {
		log.Error("failed building ecommerce app", "err", err)
		os.Exit(1)
	}

	log.Info("ecommerce SSR server listening", "addr", cfg.Addr())
	if err := app.Run(context.Background()); err != nil {
		log.Error("server exited", "err", err)
		os.Exit(1)
	}
}

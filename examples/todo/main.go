package main

import (
	"context"
	"embed"
	"io/fs"
	"log/slog"
	"os"

	"todo/config"
	"todo/db/migrations"
	"todo/db/seeds"
	"todo/internal/modules/todos"

	"github.com/ishubhamsingh2e/bourbon/framework/core"
	"github.com/ishubhamsingh2e/bourbon/framework/database"
	"github.com/ishubhamsingh2e/bourbon/framework/database/migrator"
	"github.com/ishubhamsingh2e/bourbon/framework/router"
	"github.com/ishubhamsingh2e/bourbon/framework/template"
)

//go:embed templates static
var assetsFS embed.FS

func buildApp(cfg *config.Settings, db database.DB, log *slog.Logger) (*core.App, error) {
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
		core.WithRenderer(views),
		core.WithStandardErrors(log),
	)

	app.Use(
		router.Recovery(log),
		router.Logger(log),
		router.WithDB(db),
		router.Static(staticFS, router.StaticOptions{Prefix: "/static"}),
	)

	app.Router().Get("/static/*", func(c *core.Context) error {
		return c.Text(404, "Not Found")
	})
	todos.RegisterRoutes(app.Router(), todos.NewHandler())
	return app, nil
}

func main() {
	log := slog.New(slog.NewTextHandler(os.Stdout, nil))
	cfg := config.Load()

	db, err := cfg.DBDriver().Open()
	if err != nil {
		log.Error("failed opening sqlite", "err", err)
		os.Exit(1)
	}
	defer db.Close()

	ctx := database.WithDB(context.Background(), db)
	if err := migrator.NewGoRunner(db, nil, migrations.All()...).Migrate(ctx); err != nil {
		log.Error("migration failed", "err", err)
		os.Exit(1)
	}

	if cfg.SeedOnBoot {
		if _, err := seeds.SeedTodos(ctx, false); err != nil {
			log.Error("seed failed", "err", err)
			os.Exit(1)
		}
	}

	app, err := buildApp(cfg, db, log)
	if err != nil {
		log.Error("failed configuring app", "err", err)
		os.Exit(1)
	}

	log.Info("todo SSR server listening", "addr", cfg.Addr())
	if err := app.Run(context.Background()); err != nil {
		log.Error("server exited", "err", err)
		os.Exit(1)
	}
}

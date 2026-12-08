package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"

	"chat/config"
	"chat/internal/chat"

	"github.com/ishubhamsingh2e/bourbon/framework/core"
	"github.com/ishubhamsingh2e/bourbon/framework/realtime"
	"github.com/ishubhamsingh2e/bourbon/adapters/stdlib/realtime/inprocess"
	"github.com/ishubhamsingh2e/bourbon/framework/router"
)

type realtimeLifecycle struct {
	srv *http.Server
}

func (l *realtimeLifecycle) Start(ctx context.Context) error {
	go func() {
		if err := l.srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			slog.Error("realtime server failed", "err", err)
		}
	}()
	return nil
}

func (l *realtimeLifecycle) Shutdown(ctx context.Context) error {
	return l.srv.Shutdown(ctx)
}

func buildApp(cfg *config.Settings, hub realtime.Hub, log *slog.Logger) *core.App {
	store := chat.NewStore()
	handler := chat.NewHandler(store, hub, []byte(cfg.ChatSecret))

	mux := http.NewServeMux()
	mux.HandleFunc("/api/rooms/", handler.StreamHTTP())
	rtAddr := os.Getenv("REALTIME_ADDR")
	if rtAddr == "" {
		rtAddr = ":8081"
	}

	app := router.NewApp(
		core.WithAddr(cfg.Addr()),
		core.WithStandardErrors(log),
		core.WithLifecycle(&realtimeLifecycle{
			srv: realtime.NewHTTP2Server(rtAddr, mux),
		}),
	)

	app.Use(
		router.Recovery(log),
		router.Logger(log),
		router.CORS(),
	)

	chat.RegisterRoutes(app.Router(), handler)

	if info, err := os.Stat(cfg.FrontendDir); err == nil && info.IsDir() {
		app.Use(router.Static(os.DirFS(cfg.FrontendDir), router.StaticOptions{
			Prefix:    "/",
			IndexFile: "index.html",
		}))
		app.Router().Handle("/", func(c *core.Context) error {
			return c.File(filepath.Join(cfg.FrontendDir, "index.html"))
		})
		app.Router().Handle("/*", func(c *core.Context) error {
			return c.File(filepath.Join(cfg.FrontendDir, "index.html"))
		})
	} else {
		app.Router().Handle("/", func(c *core.Context) error {
			return c.HTML(http.StatusOK, `<!doctype html><html><body><h1>Bourbon Chat</h1><p>Build frontend assets with <code>cd frontend && bun install && bun run build</code>.</p></body></html>`)
		})
	}

	return app
}

func main() {
	log := slog.New(slog.NewTextHandler(os.Stdout, nil))
	cfg := config.Load()
	hub := inprocess.New()

	app := buildApp(cfg, hub, log)
	log.Info("realtime chat server listening", "addr", cfg.Addr())
	if err := app.Run(context.Background()); err != nil {
		log.Error("server exited", "err", err)
		os.Exit(1)
	}
}

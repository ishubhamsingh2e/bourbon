package core_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ishubhamsingh2e/bourbon/framework/core"
	"github.com/ishubhamsingh2e/bourbon/framework/task"
)

func TestContextImplementsStdContextAndTimeoutError504(t *testing.T) {
	app := core.New()
	app.Router().Get("/timeout", func(c *core.Context) error {
		_, err := task.Timeout(c, 10*time.Millisecond, func(ctx context.Context) (int, error) {
			return 0, task.Sleep(ctx, time.Second)
		})
		return err
	})

	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/timeout", nil))
	if rec.Code != http.StatusGatewayTimeout {
		t.Fatalf("expected 504 Gateway Timeout, got %d (%s)", rec.Code, rec.Body.String())
	}
}

func TestBackgroundDetachesCancelDrainsOnShutdownAndRecoversPanics(t *testing.T) {
	var reported atomic.Int32
	var finished atomic.Bool

	app := core.New(core.WithBackgroundErrorHandler(func(_ context.Context, err error) {
		if err != nil {
			reported.Add(1)
		}
	}))

	started := make(chan struct{})
	app.Router().Get("/bg", func(c *core.Context) error {
		c.Background(func(ctx context.Context) error {
			close(started)
			// Request context will be canceled right after ServeHTTP returns,
			// but detached background ctx must remain active.
			if ctx.Err() != nil {
				return errors.New("expected detached context")
			}
			time.Sleep(30 * time.Millisecond)
			finished.Store(true)
			return nil
		})
		c.Background(func(context.Context) error {
			panic("bg-panic")
		})
		return c.NoContent(http.StatusAccepted)
	})

	reqCtx, cancel := context.WithCancel(context.Background())
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/bg", nil).WithContext(reqCtx))
	cancel() // simulate client disconnect

	<-started
	if err := app.Shutdown(context.Background()); err != nil {
		t.Fatalf("Shutdown failed: %v", err)
	}
	if !finished.Load() {
		t.Fatalf("expected App.Shutdown to wait for in-flight background task")
	}
	if reported.Load() != 1 {
		t.Fatalf("expected 1 recovered panic error reported, got %d", reported.Load())
	}
}

func TestBackgroundTxDeferrerCommitAndRollback(t *testing.T) {
	var ran atomic.Int32
	var commitHooks []func(context.Context) error

	txCtx := core.WithTxDeferrer(context.Background(), func(fn func(context.Context) error) {
		commitHooks = append(commitHooks, fn)
	})

	core.Background(txCtx, func(context.Context) error {
		ran.Add(1)
		return nil
	})
	if ran.Load() != 0 {
		t.Fatalf("expected Background task to wait for transaction commit")
	}
	for _, h := range commitHooks {
		_ = h(context.Background())
	}
	time.Sleep(20 * time.Millisecond)
	if ran.Load() != 1 {
		t.Fatalf("expected Background task to run after commit, got %d", ran.Load())
	}
}

func TestTicksWhenRunTickAndRunOnShutdown(t *testing.T) {
	var serverTicks, workerTicks, shutdownTicks atomic.Int32

	app := core.New(core.WithTicks(
		core.Tick{
			Name:          "server-flush",
			Every:         15 * time.Millisecond,
			Immediately:   true,
			RunOnShutdown: true,
			When:          func(h core.Host) bool { return h.IsServer() },
			Run: func(ctx context.Context) error {
				if h, ok := core.CurrentHost(ctx); ok && h.IsServer() {
					serverTicks.Add(1)
				} else {
					shutdownTicks.Add(1)
				}
				return nil
			},
		},
		core.Tick{
			Name:  "worker-only",
			Every: 15 * time.Millisecond,
			When:  func(h core.Host) bool { return h.IsWorker() },
			Run: func(context.Context) error {
				workerTicks.Add(1)
				return nil
			},
		},
	))

	// Deterministic RunTick
	if err := app.RunTick(context.Background(), "worker-only"); err != nil {
		t.Fatalf("RunTick failed: %v", err)
	}
	if workerTicks.Load() != 1 {
		t.Fatalf("expected workerTicks=1 from RunTick, got %d", workerTicks.Load())
	}

	app.StartTicks(context.Background(), core.Host{Kind: "server"})
	time.Sleep(40 * time.Millisecond)
	if err := app.Shutdown(context.Background()); err != nil {
		t.Fatalf("Shutdown failed: %v", err)
	}
	if serverTicks.Load() == 0 {
		t.Fatalf("expected server-flush tick to run at least once")
	}
	if workerTicks.Load() != 1 {
		t.Fatalf("expected worker-only tick not to run on server host, got %d", workerTicks.Load())
	}
	if shutdownTicks.Load() != 1 {
		t.Fatalf("expected RunOnShutdown tick to run once on shutdown, got %d", shutdownTicks.Load())
	}
}

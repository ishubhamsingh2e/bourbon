package core

import (
	stdctx "context"
	"fmt"
	"log/slog"
	"runtime/debug"
)

type appCtxKey struct{}
type txDeferCtxKey struct{}

// WithApp attaches app to ctx so Background and Tick handlers can resolve the owning App.
func WithApp(ctx stdctx.Context, app *App) stdctx.Context {
	if ctx == nil {
		ctx = stdctx.Background()
	}
	if app == nil {
		return ctx
	}
	return stdctx.WithValue(ctx, appCtxKey{}, app)
}

// AppFromContext returns the *App attached to ctx, or nil if none is present.
func AppFromContext(ctx stdctx.Context) *App {
	if ctx == nil {
		return nil
	}
	app, _ := ctx.Value(appCtxKey{}).(*App)
	return app
}

// WithTxDeferrer attaches a post-commit deferral hook to ctx so Background tasks
// started inside a database transaction run only after the transaction commits.
func WithTxDeferrer(ctx stdctx.Context, fn func(func(stdctx.Context) error)) stdctx.Context {
	if ctx == nil || fn == nil {
		return ctx
	}
	return stdctx.WithValue(ctx, txDeferCtxKey{}, fn)
}

// WithBackgroundErrorHandler sets a callback for errors and recovered panics from Background tasks and Ticks.
func WithBackgroundErrorHandler(fn func(stdctx.Context, error)) Option {
	return func(a *App) {
		a.bgErrHandler = fn
	}
}

// Background runs fn in a detached goroutine that preserves application, user, and trace values
// without inheriting request cancellation.
//
// If ctx is inside an active database transaction with a commit deferrer, fn starts only after commit.
// When an App is attached to ctx, App.Shutdown waits for fn to finish before exiting.
func Background(ctx stdctx.Context, fn func(stdctx.Context) error) {
	if fn == nil {
		return
	}
	if ctx == nil {
		ctx = stdctx.Background()
	}

	app := AppFromContext(ctx)
	detached := stdctx.WithoutCancel(ctx)
	if app != nil {
		detached = WithApp(detached, app)
	}

	launch := func(runCtx stdctx.Context) {
		if app != nil {
			app.bgWG.Add(1)
		}
		go func() {
			if app != nil {
				defer app.bgWG.Done()
			}
			err := executeSafely(runCtx, fn)
			if err != nil {
				reportBackgroundError(app, runCtx, err)
			}
		}()
	}

	if deferFn, ok := ctx.Value(txDeferCtxKey{}).(func(func(stdctx.Context) error)); ok && deferFn != nil {
		deferFn(func(_ stdctx.Context) error {
			launch(detached)
			return nil
		})
		return
	}

	launch(detached)
}

func executeSafely(ctx stdctx.Context, fn func(stdctx.Context) error) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("core: panic recovered in background task: %v\n%s", r, debug.Stack())
		}
	}()
	return fn(ctx)
}

func reportBackgroundError(app *App, ctx stdctx.Context, err error) {
	if app != nil && app.bgErrHandler != nil {
		app.bgErrHandler(ctx, err)
		return
	}
	slog.Default().ErrorContext(ctx, "background task failed", "err", err)
}

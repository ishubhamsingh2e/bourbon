package core

import (
	stdctx "context"
	"fmt"
	mathrand "math/rand/v2"
	"time"
)

type hostCtxKey struct{}

// Host describes the process role executing a Tick.
type Host struct {
	Kind       string
	Connection string
	Queues     []string
	Command    string
}

// IsServer reports whether the current process is the HTTP server.
func (h Host) IsServer() bool { return h.Kind == "server" }

// IsWorker reports whether the current process is a queue worker.
func (h Host) IsWorker() bool { return h.Kind == "worker" }

// IsCommand reports whether the current process is a long-running console command.
func (h Host) IsCommand() bool { return h.Kind == "command" }

// CurrentHost returns the Host attached to ctx, if any.
func CurrentHost(ctx stdctx.Context) (Host, bool) {
	if ctx == nil {
		return Host{}, false
	}
	h, ok := ctx.Value(hostCtxKey{}).(Host)
	return h, ok
}

// Tick configures a process-local periodic function managed by App.
type Tick struct {
	Name          string
	Every         time.Duration
	Immediately   bool
	Jitter        time.Duration
	RunOnShutdown bool
	When          func(Host) bool
	Run           func(stdctx.Context) error
}

// WithTicks registers periodic process-local ticks on App.
func WithTicks(ticks ...Tick) Option {
	return func(a *App) {
		a.ticks = append(a.ticks, ticks...)
	}
}

// StartTicks launches non-overlapping loops for all ticks whose When predicate matches host.
func (a *App) StartTicks(ctx stdctx.Context, host Host) {
	if len(a.ticks) == 0 {
		return
	}
	if ctx == nil {
		ctx = stdctx.Background()
	}

	a.tickMu.Lock()
	if a.tickCancel != nil {
		a.tickCancel()
	}
	loopCtx, cancel := stdctx.WithCancel(WithApp(stdctx.WithValue(ctx, hostCtxKey{}, host), a))
	a.tickCancel = cancel
	ticks := append([]Tick(nil), a.ticks...)
	a.tickMu.Unlock()

	for _, t := range ticks {
		if t.Run == nil || t.Every <= 0 {
			continue
		}
		if t.When != nil && !t.When(host) {
			continue
		}
		a.tickWG.Add(1)
		go a.runTickLoop(loopCtx, t)
	}
}

func (a *App) runTickLoop(ctx stdctx.Context, t Tick) {
	defer a.tickWG.Done()

	if t.Immediately {
		if err := executeSafely(ctx, t.Run); err != nil {
			reportBackgroundError(a, ctx, fmt.Errorf("tick %q: %w", t.Name, err))
		}
	}

	for {
		delay := nextTickDelay(t.Every, t.Jitter)
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
			if err := executeSafely(ctx, t.Run); err != nil {
				reportBackgroundError(a, ctx, fmt.Errorf("tick %q: %w", t.Name, err))
			}
		}
	}
}

func nextTickDelay(every, jitter time.Duration) time.Duration {
	if jitter <= 0 || jitter >= every {
		return every
	}
	delta := mathrand.N(2*jitter) - jitter
	d := every + delta
	if d <= 0 {
		return every
	}
	return d
}

// RunTick executes a registered tick by name once (intended for deterministic tests).
func (a *App) RunTick(ctx stdctx.Context, name string) error {
	if ctx == nil {
		ctx = stdctx.Background()
	}
	ctx = WithApp(ctx, a)
	for _, t := range a.ticks {
		if t.Name == name {
			if t.Run == nil {
				return nil
			}
			return executeSafely(ctx, t.Run)
		}
	}
	return fmt.Errorf("core: tick %q not found", name)
}

func (a *App) stopTicks(ctx stdctx.Context) {
	a.tickMu.Lock()
	cancel := a.tickCancel
	a.tickCancel = nil
	ticks := append([]Tick(nil), a.ticks...)
	a.tickMu.Unlock()

	if cancel != nil {
		cancel()
	}
	a.tickWG.Wait()

	runCtx := WithApp(ctx, a)
	for _, t := range ticks {
		if t.RunOnShutdown && t.Run != nil {
			if err := executeSafely(runCtx, t.Run); err != nil {
				reportBackgroundError(a, runCtx, fmt.Errorf("tick %q shutdown: %w", t.Name, err))
			}
		}
	}
}

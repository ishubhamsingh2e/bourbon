// Package task provides structured concurrency primitives with automatic panic recovery,
// error cancellation propagation, bounded worker pools, timeouts, and future handles.
package task

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"runtime/debug"
	"sync"
	"time"
)

// PanicError wraps a panic value recovered inside a task goroutine.
type PanicError struct {
	Value any
	Stack []byte
}

func (e *PanicError) Error() string {
	return fmt.Sprintf("task: panic recovered: %v", e.Value)
}

// TimeoutError is returned by Timeout when the configured deadline expires before the task completes.
type TimeoutError struct {
	Duration time.Duration
	Err      error
}

func (e *TimeoutError) Error() string {
	return fmt.Sprintf("task: timed out after %s", e.Duration)
}

func (e *TimeoutError) Unwrap() error {
	return e.Err
}

// StatusCode maps TimeoutError to HTTP 504 Gateway Timeout when returned from a handler.
func (e *TimeoutError) StatusCode() int {
	return http.StatusGatewayTimeout
}

func normalizeCtx(ctx context.Context) context.Context {
	if ctx == nil {
		return context.Background()
	}
	return ctx
}

func callSafe(ctx context.Context, fn func(context.Context) error) (err error) {
	if fn == nil {
		return nil
	}
	defer func() {
		if r := recover(); r != nil {
			err = &PanicError{Value: r, Stack: debug.Stack()}
		}
	}()
	return fn(ctx)
}

func callSafeVal[T any](ctx context.Context, fn func(context.Context) (T, error)) (res T, err error) {
	if fn == nil {
		return res, nil
	}
	defer func() {
		if r := recover(); r != nil {
			err = &PanicError{Value: r, Stack: debug.Stack()}
		}
	}()
	return fn(ctx)
}

// Group coordinates a dynamic set of concurrent tasks sharing a cancellable context.
type Group struct {
	ctx    context.Context
	cancel context.CancelCauseFunc
	wg     sync.WaitGroup
	once   sync.Once
	err    error
}

// NewGroup creates a new Group derived from ctx.
// When any task returns a non-nil error or panics, sibling task contexts are canceled with that cause.
func NewGroup(ctx context.Context) *Group {
	gCtx, cancel := context.WithCancelCause(normalizeCtx(ctx))
	return &Group{
		ctx:    gCtx,
		cancel: cancel,
	}
}

// Go starts fn in a new goroutine managed by the Group.
func (g *Group) Go(fn func(context.Context) error) {
	g.wg.Add(1)
	go func() {
		defer g.wg.Done()
		if err := callSafe(g.ctx, fn); err != nil {
			g.once.Do(func() {
				g.err = err
				g.cancel(err)
			})
		}
	}()
}

// Wait blocks until all tasks started in the Group finish and returns the first error, if any.
func (g *Group) Wait() error {
	g.wg.Wait()
	g.cancel(g.err)
	return g.err
}

// Run executes all functions concurrently and waits for all to complete.
// On the first error or panic, sibling contexts are canceled and that error is returned.
func Run(ctx context.Context, fns ...func(context.Context) error) error {
	if len(fns) == 0 {
		return nil
	}
	g := NewGroup(ctx)
	for _, fn := range fns {
		g.Go(fn)
	}
	return g.Wait()
}

// Both executes two typed functions concurrently and returns both results.
func Both[A any, B any](ctx context.Context, fnA func(context.Context) (A, error), fnB func(context.Context) (B, error)) (A, B, error) {
	var a A
	var b B
	err := Run(ctx,
		func(c context.Context) error {
			var e error
			a, e = fnA(c)
			return e
		},
		func(c context.Context) error {
			var e error
			b, e = fnB(c)
			return e
		},
	)
	return a, b, err
}

// First races fns concurrently and returns the result of the first function to return,
// immediately canceling the remaining functions' contexts without waiting for them.
func First[T any](ctx context.Context, fns ...func(context.Context) (T, error)) (T, error) {
	var zero T
	if len(fns) == 0 {
		return zero, errors.New("task: First requires at least one function")
	}

	raceCtx, cancel := context.WithCancel(normalizeCtx(ctx))
	defer cancel()

	type outcome struct {
		val T
		err error
	}
	ch := make(chan outcome, 1)
	var once sync.Once

	for _, fn := range fns {
		go func() {
			val, err := callSafeVal(raceCtx, fn)
			once.Do(func() {
				ch <- outcome{val: val, err: err}
				cancel()
			})
		}()
	}

	select {
	case out := <-ch:
		return out.val, out.err
	case <-raceCtx.Done():
		return zero, raceCtx.Err()
	}
}

// Map applies fn to each item in items with at most limit concurrent goroutines,
// returning results in the original order of items.
func Map[In any, Out any](ctx context.Context, items []In, limit int, fn func(context.Context, In) (Out, error)) ([]Out, error) {
	if len(items) == 0 {
		return nil, nil
	}
	if limit <= 0 {
		limit = len(items)
	}
	if limit > len(items) {
		limit = len(items)
	}

	out := make([]Out, len(items))
	g := NewGroup(ctx)
	sem := make(chan struct{}, limit)

	for i, item := range items {
		if g.ctx.Err() != nil {
			break
		}
		select {
		case sem <- struct{}{}:
		case <-g.ctx.Done():
			return nil, g.Wait()
		}
		g.Go(func(c context.Context) error {
			defer func() { <-sem }()
			val, err := fn(c, item)
			if err != nil {
				return err
			}
			out[i] = val
			return nil
		})
	}

	if err := g.Wait(); err != nil {
		return nil, err
	}
	return out, nil
}

// Each applies fn to each item in items with at most limit concurrent goroutines.
func Each[In any](ctx context.Context, items []In, limit int, fn func(context.Context, In) error) error {
	_, err := Map(ctx, items, limit, func(c context.Context, item In) (struct{}, error) {
		return struct{}{}, fn(c, item)
	})
	return err
}

// Timeout runs fn with deadline d and returns immediately if d expires first with *TimeoutError.
func Timeout[T any](ctx context.Context, d time.Duration, fn func(context.Context) (T, error)) (T, error) {
	var zero T
	tCtx, cancel := context.WithTimeout(normalizeCtx(ctx), d)
	defer cancel()

	type outcome struct {
		val T
		err error
	}
	ch := make(chan outcome, 1)
	go func() {
		val, err := callSafeVal(tCtx, fn)
		ch <- outcome{val: val, err: err}
	}()

	select {
	case out := <-ch:
		return out.val, out.err
	case <-tCtx.Done():
		if errors.Is(tCtx.Err(), context.DeadlineExceeded) {
			return zero, &TimeoutError{Duration: d, Err: tCtx.Err()}
		}
		return zero, tCtx.Err()
	}
}

// Sleep pauses for duration d or returns early with ctx.Err() if ctx is canceled.
func Sleep(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return nil
	}
	ctx = normalizeCtx(ctx)
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Task represents an in-flight asynchronous computation started by Go.
type Task[T any] struct {
	done chan struct{}
	val  T
	err  error
}

// Go starts fn in a new goroutine with panic recovery and returns a *Task handle immediately.
func Go[T any](ctx context.Context, fn func(context.Context) (T, error)) *Task[T] {
	ctx = normalizeCtx(ctx)
	t := &Task[T]{done: make(chan struct{})}
	go func() {
		defer close(t.done)
		t.val, t.err = callSafeVal(ctx, fn)
	}()
	return t
}

// Wait blocks until the Task finishes and returns its result or error (including recovered panics).
func (t *Task[T]) Wait() (T, error) {
	<-t.done
	return t.val, t.err
}

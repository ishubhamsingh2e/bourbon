package core

import (
	stdctx "context"
	"errors"
	"sync"
)

// Closers tracks opened infrastructure adapters and closes them in reverse (LIFO) order.
type Closers struct {
	mu    sync.Mutex
	funcs []func(stdctx.Context) error
}

// NewClosers creates a new reverse-order resource closer stack.
func NewClosers() *Closers {
	return &Closers{}
}

// Add registers a cleanup callback to execute during Close.
func (c *Closers) Add(fn func(stdctx.Context) error) {
	if c == nil || fn == nil {
		return
	}
	c.mu.Lock()
	c.funcs = append(c.funcs, fn)
	c.mu.Unlock()
}

// Close runs all registered cleanup callbacks in reverse registration order.
func (c *Closers) Close(ctx stdctx.Context) error {
	if c == nil {
		return nil
	}
	if ctx == nil {
		ctx = stdctx.Background()
	}
	c.mu.Lock()
	fns := append([]func(stdctx.Context) error(nil), c.funcs...)
	c.funcs = nil
	c.mu.Unlock()

	var errs []error
	for i := len(fns) - 1; i >= 0; i-- {
		if err := fns[i](ctx); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// Track registers v's Shutdown(context.Context) error or Close() error method on c when err is nil.
func Track[T any](c *Closers, v T, err error) (T, error) {
	if err != nil {
		return v, err
	}
	if c != nil {
		switch x := any(v).(type) {
		case interface{ Shutdown(stdctx.Context) error }:
			c.Add(x.Shutdown)
		case interface{ Close() error }:
			c.Add(func(stdctx.Context) error { return x.Close() })
		}
	}
	return v, nil
}

// OpenTracked opens driver d and automatically registers the returned resource with c.
func OpenTracked[T any](c *Closers, d interface{ Open() (T, error) }) (T, error) {
	v, err := d.Open()
	return Track(c, v, err)
}

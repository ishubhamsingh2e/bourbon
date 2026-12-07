package di

import (
	"context"
	"errors"
	"fmt"

	"github.com/ishubhamsingh2e/bourbon/framework/core"
)

// Module defines a 3-phase lifecycle contract for modular application slices.
type Module interface {
	Register(c *Container) error
	Boot(ctx context.Context, app *core.App) error
	Shutdown(ctx context.Context) error
}

// Registry orchestrates Module registration, booting, and reverse-order shutdown as a core.Lifecycle.
type Registry struct {
	container *Container
	app       *core.App
	modules   []Module
}

// NewRegistry creates a Registry binding a Container and Modules to a core.App.
func NewRegistry(c *Container, app *core.App, modules ...Module) *Registry {
	if c == nil {
		c = New()
	}
	return &Registry{
		container: c,
		app:       app,
		modules:   modules,
	}
}

// Container returns the Registry's DI container.
func (r *Registry) Container() *Container {
	return r.container
}

// Start registers and boots all configured modules in order.
func (r *Registry) Start(ctx context.Context) error {
	for _, m := range r.modules {
		if err := m.Register(r.container); err != nil {
			return fmt.Errorf("di: module register error: %w", err)
		}
	}
	for _, m := range r.modules {
		if err := m.Boot(ctx, r.app); err != nil {
			return fmt.Errorf("di: module boot error: %w", err)
		}
	}
	return nil
}

// Shutdown stops all modules in reverse registration order.
func (r *Registry) Shutdown(ctx context.Context) error {
	var errs []error
	for i := len(r.modules) - 1; i >= 0; i-- {
		if err := r.modules[i].Shutdown(ctx); err != nil {
			errs = append(errs, fmt.Errorf("di: module shutdown error: %w", err))
		}
	}
	return errors.Join(errs...)
}

var _ core.Lifecycle = (*Registry)(nil)

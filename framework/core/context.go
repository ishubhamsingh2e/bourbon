// Package core defines the minimal HTTP application shell, slim request Context, typed handlers, and lifecycle contracts.
package core

import (
	stdctx "context"
	"net/http"
	"sync"
	"time"
)

// Context wraps a Transport with Bourbon HTTP helpers.
type Context struct {
	transport Transport
	Ctx       stdctx.Context

	app          *App
	maxBodyBytes int64
	mu           sync.RWMutex
	params       map[string]string
	store        map[string]any
	sharedView   map[string]any
}

// NewContext initializes a Context backed by Go's inbuilt net/http Transport.
func NewContext(w http.ResponseWriter, r *http.Request) *Context {
	return &Context{
		transport: NewStdTransport(w, r, defaultMaxBodyBytes),
	}
}

// NewTransportContext initializes a Context wrapping an arbitrary core.Transport.
func NewTransportContext(t Transport) *Context {
	return &Context{
		transport: t,
	}
}

// CloneWithTransport creates a child Context bound to t and ctx while preserving app, params, and store metadata.
func (c *Context) CloneWithTransport(t Transport, ctx stdctx.Context) *Context {
	if c == nil {
		child := NewTransportContext(t)
		child.Ctx = ctx
		return child
	}
	c.mu.RLock()
	child := &Context{
		transport:    t,
		Ctx:          ctx,
		app:          c.app,
		maxBodyBytes: c.maxBodyBytes,
	}
	if len(c.params) > 0 {
		child.params = make(map[string]string, len(c.params))
		for k, v := range c.params {
			child.params[k] = v
		}
	}
	if len(c.store) > 0 {
		child.store = make(map[string]any, len(c.store))
		for k, v := range c.store {
			child.store[k] = v
		}
	}
	c.mu.RUnlock()
	return child
}

// RoutePattern returns the matched route pattern for the current request, or "".
func (c *Context) RoutePattern() string {
	if c == nil {
		return ""
	}
	return RoutePatternFromTransport(c.Transport())
}

func (c *Context) reset(t Transport, maxBodyBytes int64) {
	c.mu.Lock()
	c.transport = t
	c.Ctx = nil
	if t == nil {
		c.app = nil
	}
	c.maxBodyBytes = maxBodyBytes
	if len(c.params) > 0 {
		clear(c.params)
	}
	if len(c.store) > 0 {
		clear(c.store)
	}
	if len(c.sharedView) > 0 {
		clear(c.sharedView)
	}
	c.mu.Unlock()
}

// ShareView attaches a request-scoped key-value pair merged into template data on Context.View and Context.ViewLayout.
func (c *Context) ShareView(key string, val any) {
	if key == "" {
		return
	}
	c.mu.Lock()
	if c.sharedView == nil {
		c.sharedView = make(map[string]any)
	}
	c.sharedView[key] = val
	c.mu.Unlock()
}

// Transport returns the underlying HTTP Transport (inbuilt net/http by default, or an HTTP adapter).
func (c *Context) Transport() Transport {
	c.mu.RLock()
	t := c.transport
	c.mu.RUnlock()
	return t
}

// Context returns the request-scoped context.Context.
func (c *Context) Context() stdctx.Context {
	c.mu.RLock()
	ctx := c.Ctx
	t := c.transport
	c.mu.RUnlock()
	if ctx != nil {
		return ctx
	}
	if st, ok := t.(*StdTransport); ok && st.r != nil {
		return st.r.Context()
	}
	return stdctx.Background()
}

// WithContext updates the request-scoped context.Context on Context.
func (c *Context) WithContext(ctx stdctx.Context) {
	c.mu.Lock()
	c.Ctx = ctx
	c.mu.Unlock()
}

// Deadline implements context.Context.
func (c *Context) Deadline() (time.Time, bool) {
	return c.Context().Deadline()
}

// Done implements context.Context.
func (c *Context) Done() <-chan struct{} {
	return c.Context().Done()
}

// Err implements context.Context.
func (c *Context) Err() error {
	return c.Context().Err()
}

// Value implements context.Context.
func (c *Context) Value(key any) any {
	if _, ok := key.(appCtxKey); ok {
		c.mu.RLock()
		app := c.app
		c.mu.RUnlock()
		if app != nil {
			return app
		}
	}
	return c.Context().Value(key)
}

// Background runs fn in a detached goroutine tracked by the application for graceful shutdown.
// When called inside an active database transaction, execution begins only after commit.
func (c *Context) Background(fn func(stdctx.Context) error) {
	Background(c, fn)
}

// Path returns the incoming request URL path.
func (c *Context) Path() string {
	if c.transport == nil {
		return ""
	}
	return c.transport.Path()
}

// Method returns the incoming HTTP request method.
func (c *Context) Method() string {
	if c.transport == nil {
		return ""
	}
	return c.transport.Method()
}

// Cookie returns the named request cookie value.
func (c *Context) Cookie(name string) string {
	if c.transport == nil {
		return ""
	}
	return c.transport.Cookie(name)
}

// SetCookie writes an outgoing HTTP response cookie.
func (c *Context) SetCookie(ck Cookie) {
	if c.transport != nil {
		c.transport.SetCookie(ck)
	}
}

// StatusCode returns the HTTP response status code recorded on the transport.
func (c *Context) StatusCode() int {
	if c.transport == nil {
		return 0
	}
	return c.transport.StatusCode()
}

// ResponseBodyLen returns the number of response bytes written so far.
func (c *Context) ResponseBodyLen() int {
	if c.transport == nil {
		return 0
	}
	return c.transport.ResponseBodyLen()
}

// Set stores a key-value pair scoped to this request context.
func (c *Context) Set(key string, value any) {
	c.mu.Lock()
	if c.store == nil {
		c.store = make(map[string]any, 4)
	}
	c.store[key] = value
	c.mu.Unlock()
}

// Get retrieves a key-value pair from the request-scoped store.
func (c *Context) Get(key string) (any, bool) {
	c.mu.RLock()
	if c.store == nil {
		c.mu.RUnlock()
		return nil, false
	}
	val, ok := c.store[key]
	c.mu.RUnlock()
	return val, ok
}

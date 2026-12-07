// Package core defines the minimal HTTP application shell, slim request Context, typed handlers, and lifecycle contracts.
package core

import (
	stdctx "context"
	"net/http"
	"sync"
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

func (c *Context) reset(t Transport, maxBodyBytes int64) {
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
}

// Transport returns the underlying HTTP Transport (inbuilt net/http by default, or an HTTP adapter).
func (c *Context) Transport() Transport {
	return c.transport
}

// Context returns the request-scoped context.Context.
func (c *Context) Context() stdctx.Context {
	if c.Ctx != nil {
		return c.Ctx
	}
	if st, ok := c.transport.(*StdTransport); ok && st.r != nil {
		return st.r.Context()
	}
	return stdctx.Background()
}

// WithContext updates the request-scoped context.Context on Context.
func (c *Context) WithContext(ctx stdctx.Context) {
	c.Ctx = ctx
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

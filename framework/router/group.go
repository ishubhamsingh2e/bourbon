package router

import (
	"net/http"
	"strings"
)

// RouteGroup implements scoped sub-routing with path prefix compounding and isolated middleware.
type RouteGroup[H any] struct {
	parent      Router[H]
	prefix      string
	middlewares []MiddlewareFunc[H]
}

// NewGroup creates a new RouteGroup wrapping the parent router.
func NewGroup[H any](parent Router[H], prefix string, middlewares ...MiddlewareFunc[H]) *RouteGroup[H] {
	cleanPrefix := "/" + strings.Trim(prefix, "/")
	if cleanPrefix == "/" {
		cleanPrefix = ""
	}
	return &RouteGroup[H]{
		parent:      parent,
		prefix:      cleanPrefix,
		middlewares: middlewares,
	}
}

// Use appends middleware functions to this route group.
func (g *RouteGroup[H]) Use(mw ...MiddlewareFunc[H]) {
	g.middlewares = append(g.middlewares, mw...)
}

// With returns a new RouteGroup with additional scoped middlewares.
func (g *RouteGroup[H]) With(mw ...MiddlewareFunc[H]) Router[H] {
	subMws := make([]MiddlewareFunc[H], 0, len(g.middlewares)+len(mw))
	subMws = append(subMws, g.middlewares...)
	subMws = append(subMws, mw...)
	return NewGroup(g.parent, g.prefix, subMws...)
}

func (g *RouteGroup[H]) fullPattern(pattern string) string {
	clean := "/" + strings.Trim(pattern, "/")
	if clean == "/" && g.prefix != "" {
		return g.prefix
	}
	return g.prefix + clean
}

func (g *RouteGroup[H]) wrap(h H) H {
	return wrapMiddlewareChain(h, g.middlewares)
}

// Name registers a named route pattern scoped to this group's full prefix.
func (g *RouteGroup[H]) Name(routeName, pattern string) {
	if namer, ok := g.parent.(interface{ Name(string, string) }); ok {
		namer.Name(routeName, g.fullPattern(pattern))
	}
}

// Handle registers a handler for all HTTP methods on pattern in this prefix group.
func (g *RouteGroup[H]) Handle(pattern string, handler H) {
	g.parent.Handle(g.fullPattern(pattern), g.wrap(handler))
}

// Method registers a handler for a specific HTTP method and pattern in this prefix group.
func (g *RouteGroup[H]) Method(method, pattern string, handler H) {
	g.parent.Method(method, g.fullPattern(pattern), g.wrap(handler))
}

// Get registers a handler for HTTP GET requests on this prefix group.
func (g *RouteGroup[H]) Get(pattern string, handler H) { g.Method(http.MethodGet, pattern, handler) }

// Post registers a handler for HTTP POST requests on this prefix group.
func (g *RouteGroup[H]) Post(pattern string, handler H) { g.Method(http.MethodPost, pattern, handler) }

// Put registers a handler for HTTP PUT requests on this prefix group.
func (g *RouteGroup[H]) Put(pattern string, handler H) { g.Method(http.MethodPut, pattern, handler) }

// Patch registers a handler for HTTP PATCH requests on this prefix group.
func (g *RouteGroup[H]) Patch(pattern string, handler H) {
	g.Method(http.MethodPatch, pattern, handler)
}

// Delete registers a handler for HTTP DELETE requests on this prefix group.
func (g *RouteGroup[H]) Delete(pattern string, handler H) {
	g.Method(http.MethodDelete, pattern, handler)
}

// Options registers a handler for HTTP OPTIONS requests on this prefix group.
func (g *RouteGroup[H]) Options(pattern string, handler H) {
	g.Method(http.MethodOptions, pattern, handler)
}

// Prefix creates a nested sub-router with a compounded path prefix.
func (g *RouteGroup[H]) Prefix(pattern string, fn func(r Router[H])) Router[H] {
	sub := NewGroup(g, pattern)
	if fn != nil {
		fn(sub)
	}
	return sub
}

type mwMounter[H any] interface {
	mountWithMW(pattern string, handler http.Handler, mws []MiddlewareFunc[H])
}

// Mount mounts an http.Handler onto the group prefix, inheriting group and parent middlewares.
func (g *RouteGroup[H]) Mount(pattern string, handler http.Handler) {
	g.mountWithMW(g.fullPattern(pattern), handler, nil)
}

func (g *RouteGroup[H]) mountWithMW(pattern string, handler http.Handler, childMWs []MiddlewareFunc[H]) {
	combined := make([]MiddlewareFunc[H], 0, len(g.middlewares)+len(childMWs))
	combined = append(combined, g.middlewares...)
	combined = append(combined, childMWs...)
	if m, ok := g.parent.(mwMounter[H]); ok {
		m.mountWithMW(pattern, handler, combined)
		return
	}
	g.parent.Mount(pattern, handler)
}

// NotFound delegates custom 404 handler registration to the parent router.
func (g *RouteGroup[H]) NotFound(h H) {
	g.parent.NotFound(h)
}

// MethodNotAllowed delegates custom 405 handler registration to the parent router.
func (g *RouteGroup[H]) MethodNotAllowed(h H) {
	g.parent.MethodNotAllowed(h)
}

// ServeHTTP delegates HTTP serving to the parent router.
func (g *RouteGroup[H]) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	g.parent.ServeHTTP(w, r)
}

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
	wrapped := h
	for i := len(g.middlewares) - 1; i >= 0; i-- {
		wrapped = g.middlewares[i](wrapped)
	}
	return wrapped
}

// Method registers a handler for a specific HTTP method with group middlewares and prefix.
func (g *RouteGroup[H]) Method(method, pattern string, handler H) {
	g.parent.Method(method, g.fullPattern(pattern), g.wrap(handler))
}

// Name registers a named route pattern scoped to this group's full prefix.
func (g *RouteGroup[H]) Name(routeName, pattern string) {
	if namer, ok := g.parent.(interface{ Name(string, string) }); ok {
		namer.Name(routeName, g.fullPattern(pattern))
	}
}

// MethodFunc registers an HTTP method handler.
func (g *RouteGroup[H]) MethodFunc(method, pattern string, h H) {
	g.Method(method, pattern, h)
}

// Handle registers a handler for all methods.
func (g *RouteGroup[H]) Handle(pattern string, handler H) {
	g.parent.Handle(g.fullPattern(pattern), g.wrap(handler))
}

// HandleFunc registers a handler for all methods.
func (g *RouteGroup[H]) HandleFunc(pattern string, h H) {
	g.Handle(pattern, h)
}

// Get registers a GET route on this group.
func (g *RouteGroup[H]) Get(pattern string, h H) {
	g.Method(http.MethodGet, pattern, h)
}

// Post registers a POST route on this group.
func (g *RouteGroup[H]) Post(pattern string, h H) {
	g.Method(http.MethodPost, pattern, h)
}

// Put registers a PUT route on this group.
func (g *RouteGroup[H]) Put(pattern string, h H) {
	g.Method(http.MethodPut, pattern, h)
}

// Patch registers a PATCH route on this group.
func (g *RouteGroup[H]) Patch(pattern string, h H) {
	g.Method(http.MethodPatch, pattern, h)
}

// Delete registers a DELETE route on this group.
func (g *RouteGroup[H]) Delete(pattern string, h H) {
	g.Method(http.MethodDelete, pattern, h)
}

// Options registers an OPTIONS route on this group.
func (g *RouteGroup[H]) Options(pattern string, h H) {
	g.Method(http.MethodOptions, pattern, h)
}

// Head registers a HEAD route on this group.
func (g *RouteGroup[H]) Head(pattern string, h H) {
	g.Method(http.MethodHead, pattern, h)
}

// Connect registers a CONNECT route on this group.
func (g *RouteGroup[H]) Connect(pattern string, h H) {
	g.Method(http.MethodConnect, pattern, h)
}

// Trace registers a TRACE route on this group.
func (g *RouteGroup[H]) Trace(pattern string, h H) {
	g.Method(http.MethodTrace, pattern, h)
}

// Query registers a QUERY route on this group.
func (g *RouteGroup[H]) Query(pattern string, h H) {
	g.Method(MethodQuery, pattern, h)
}

// Group creates an inline nested route group under this group.
func (g *RouteGroup[H]) Group(fn func(r Router[H])) Router[H] {
	sub := NewGroup(g, "")
	if fn != nil {
		fn(sub)
	}
	return sub
}

// Route creates a nested route group with a path prefix.
func (g *RouteGroup[H]) Route(pattern string, fn func(r Router[H])) Router[H] {
	sub := NewGroup(g, pattern)
	if fn != nil {
		fn(sub)
	}
	return sub
}

// Mount mounts an http.Handler onto the group prefix.
func (g *RouteGroup[H]) Mount(pattern string, handler http.Handler) {
	g.parent.Mount(g.fullPattern(pattern), handler)
}

// NotFound sets custom 404 handler on parent router.
func (g *RouteGroup[H]) NotFound(h H) {
	g.parent.NotFound(h)
}

// MethodNotAllowed sets custom 405 handler on parent router.
func (g *RouteGroup[H]) MethodNotAllowed(h H) {
	g.parent.MethodNotAllowed(h)
}

// ServeHTTP implements http.Handler.
func (g *RouteGroup[H]) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	g.parent.ServeHTTP(w, r)
}

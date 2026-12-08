// Package router provides the native Radix Trie routing engine, Chi-inspired route grouping,
// and standard HTTP middlewares for Bourbon.
package router

import (
	"github.com/ishubhamsingh2e/bourbon/framework/core"
)

// MethodQuery is the HTTP QUERY method.
const MethodQuery = core.MethodQuery

// MiddlewareFunc wraps a handler of type H to provide pre/post request interception.
type MiddlewareFunc[H any] = core.MiddlewareFunc[H]

// HTTPMiddleware is a middleware wrapping a Bourbon core.HandlerFunc.
type HTTPMiddleware = core.HTTPMiddleware

// Middleware adapts a flat (c, next) function into an HTTPMiddleware.
func Middleware(fn func(c *core.Context, next core.HandlerFunc) error) HTTPMiddleware {
	return core.Middleware(fn)
}

// DispatchFunc invokes a matched handler H for an incoming core.Transport request.
type DispatchFunc[H any] = core.DispatchFunc[H]

// RouteInfo describes a registered HTTP method, pattern, and declared parameter types on Engine.
type RouteInfo = core.RouteInfo

// Router defines the generic routing contract for Bourbon applications.
type Router[H any] = core.Router[H]

// NewApp constructs a *core.App wired with Bourbon's Radix Trie router.
// By default it uses Go's inbuilt net/http server (or a single registered HTTP adapter);
// pass core.WithHTTPDriver to select an engine explicitly.
func NewApp(opts ...core.Option) *core.App {
	var app *core.App
	eng := New(func(h core.HandlerFunc, t core.Transport) {
		app.DispatchHandler(h, t)
	})
	allOpts := make([]core.Option, 0, len(opts)+1)
	allOpts = append(allOpts, core.WithRouter(eng))
	allOpts = append(allOpts, opts...)
	app = core.New(allOpts...)
	return app
}

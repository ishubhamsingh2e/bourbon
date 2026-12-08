package core

import (
	"net/http"
	"reflect"
	"strings"
	"sync"
)

// MethodQuery is the HTTP QUERY method.
const MethodQuery = "QUERY"

// MiddlewareFunc wraps a handler of type H to provide pre/post request interception.
type MiddlewareFunc[H any] func(H) H

// HTTPMiddleware is a middleware wrapping a Bourbon HandlerFunc.
type HTTPMiddleware = MiddlewareFunc[HandlerFunc]

// Middleware adapts a flat (c, next) function into an HTTPMiddleware.
// If fn is nil, it returns a pass-through middleware.
func Middleware(fn func(c *Context, next HandlerFunc) error) HTTPMiddleware {
	if fn == nil {
		return func(next HandlerFunc) HandlerFunc {
			return next
		}
	}
	return func(next HandlerFunc) HandlerFunc {
		return func(c *Context) error {
			return fn(c, next)
		}
	}
}

// DispatchFunc invokes a matched handler H for an incoming Transport request.
type DispatchFunc[H any] func(H, Transport)

// RouteInfo describes a registered HTTP method, pattern, and optional typed metadata.
type RouteInfo struct {
	Method      string            `json:"method"`
	Pattern     string            `json:"pattern"`
	Name        string            `json:"name,omitempty"`
	ParamTypes  map[string]string `json:"param_types,omitempty"`
	Summary     string            `json:"summary,omitempty"`
	Tags        []string          `json:"tags,omitempty"`
	RequestType reflect.Type      `json:"-"`
	ResultType  reflect.Type      `json:"-"`
}

// Router defines the generic routing contract for Bourbon applications.
type Router[H any] interface {
	Use(middlewares ...MiddlewareFunc[H])
	With(middlewares ...MiddlewareFunc[H]) Router[H]

	Prefix(pattern string, fn func(r Router[H])) Router[H]
	Mount(pattern string, handler http.Handler)

	Handle(pattern string, handler H)
	Method(method, pattern string, handler H)
	Get(pattern string, handler H)
	Post(pattern string, handler H)
	Put(pattern string, handler H)
	Patch(pattern string, handler H)
	Delete(pattern string, handler H)
	Options(pattern string, handler H)

	NotFound(h H)
	MethodNotAllowed(h H)

	ServeHTTP(w http.ResponseWriter, r *http.Request)
}

// TransportDispatcher is optionally implemented by routers that dispatch directly over core.Transport.
type TransportDispatcher interface {
	ServeTransport(t Transport)
	Compile()
}

type paramLookupKey struct{}
type routePatternKey struct{}

// SetTransportRoutePattern attaches the matched route pattern to t.
func SetTransportRoutePattern(t Transport, pattern string) {
	if t != nil && pattern != "" {
		t.SetUserValue(routePatternKey{}, pattern)
	}
}

// RoutePatternFromTransport returns the matched route pattern attached to t, or "".
func RoutePatternFromTransport(t Transport) string {
	if t == nil {
		return ""
	}
	if p, ok := t.UserValue(routePatternKey{}).(string); ok {
		return p
	}
	return ""
}

// ParamLookup stores matched route parameters on a Transport or context.
type ParamLookup interface {
	Param(key string) string
}

type mapParamLookup map[string]string

func (m mapParamLookup) Param(key string) string {
	return m[key]
}

// SetTransportParamLookup attaches a ParamLookup implementation to t.
func SetTransportParamLookup(t Transport, lookup ParamLookup) {
	if t != nil && lookup != nil {
		t.SetUserValue(paramLookupKey{}, lookup)
	}
}

// SetTransportParams attaches matched route parameters to t.
func SetTransportParams(t Transport, params map[string]string) {
	if t != nil && len(params) > 0 {
		t.SetUserValue(paramLookupKey{}, mapParamLookup(params))
	}
}

// ParamFromTransport extracts a matched route parameter from t.
func ParamFromTransport(t Transport, key string) string {
	if t == nil {
		return ""
	}
	if lookup, ok := t.UserValue(paramLookupKey{}).(ParamLookup); ok && lookup != nil {
		return lookup.Param(key)
	}
	return ""
}

// fallbackRoute holds a single route registered on the inbuilt fallback router.
type fallbackRoute struct {
	method  string
	pattern string
	parts   []string
	handler HandlerFunc
}

// fallbackRouter provides a minimal zero-dependency inbuilt Router[HandlerFunc]
// when core.New() is constructed without an external router.
type fallbackRouter struct {
	mu               sync.RWMutex
	routes           []fallbackRoute
	mounts           []fallbackMount
	middlewares      []MiddlewareFunc[HandlerFunc]
	notFound         HandlerFunc
	methodNotAllowed HandlerFunc
	dispatch         DispatchFunc[HandlerFunc]
}

type fallbackMount struct {
	prefix  string
	handler HandlerFunc
}

func newFallbackRouter(dispatch DispatchFunc[HandlerFunc]) *fallbackRouter {
	return &fallbackRouter{dispatch: dispatch}
}

func (r *fallbackRouter) Use(mws ...MiddlewareFunc[HandlerFunc]) {
	r.mu.Lock()
	r.middlewares = append(r.middlewares, mws...)
	r.mu.Unlock()
}

func (r *fallbackRouter) With(mws ...MiddlewareFunc[HandlerFunc]) Router[HandlerFunc] {
	return &fallbackGroup{root: r, middlewares: append([]MiddlewareFunc[HandlerFunc](nil), mws...)}
}

func (r *fallbackRouter) Prefix(pattern string, fn func(Router[HandlerFunc])) Router[HandlerFunc] {
	g := &fallbackGroup{root: r, prefix: normalizeFallbackPrefix(pattern)}
	if fn != nil {
		fn(g)
	}
	return g
}

func (r *fallbackRouter) Mount(pattern string, handler http.Handler) {
	if handler == nil {
		return
	}
	prefix := normalizeFallbackPrefix(pattern)
	h := WrapHTTP(http.StripPrefix(strings.TrimSuffix(prefix, "/"), handler))
	r.mu.Lock()
	r.mounts = append(r.mounts, fallbackMount{prefix: prefix, handler: h})
	r.mu.Unlock()
}

func (r *fallbackRouter) Handle(pattern string, h HandlerFunc) {
	r.Method("*", pattern, h)
}

func (r *fallbackRouter) Method(method, pattern string, h HandlerFunc) {
	clean := normalizeFallbackPrefix(pattern)
	normMethod := strings.ToUpper(strings.TrimSpace(method))
	if normMethod == "" {
		normMethod = "*"
	}
	r.mu.Lock()
	r.routes = append(r.routes, fallbackRoute{
		method:  normMethod,
		pattern: clean,
		parts:   splitFallbackSegments(clean),
		handler: h,
	})
	r.mu.Unlock()
}

func (r *fallbackRouter) Get(pattern string, h HandlerFunc)     { r.Method(http.MethodGet, pattern, h) }
func (r *fallbackRouter) Post(pattern string, h HandlerFunc)    { r.Method(http.MethodPost, pattern, h) }
func (r *fallbackRouter) Put(pattern string, h HandlerFunc)     { r.Method(http.MethodPut, pattern, h) }
func (r *fallbackRouter) Patch(pattern string, h HandlerFunc)   { r.Method(http.MethodPatch, pattern, h) }
func (r *fallbackRouter) Delete(pattern string, h HandlerFunc)  { r.Method(http.MethodDelete, pattern, h) }
func (r *fallbackRouter) Options(pattern string, h HandlerFunc) { r.Method(http.MethodOptions, pattern, h) }

func (r *fallbackRouter) NotFound(h HandlerFunc)         { r.mu.Lock(); r.notFound = h; r.mu.Unlock() }
func (r *fallbackRouter) MethodNotAllowed(h HandlerFunc) { r.mu.Lock(); r.methodNotAllowed = h; r.mu.Unlock() }
func (r *fallbackRouter) Compile()                       {}

func (r *fallbackRouter) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	r.ServeTransport(NewStdTransport(w, req, 0))
}

func (r *fallbackRouter) ServeTransport(t Transport) {
	r.mu.RLock()
	routes := r.routes
	mounts := r.mounts
	mws := r.middlewares
	nf := r.notFound
	mna := r.methodNotAllowed
	r.mu.RUnlock()

	method := strings.ToUpper(t.Method())
	path := t.Path()
	reqParts := splitFallbackSegments(path)
	var pathMatched bool
	var allowed []string

	for _, rt := range routes {
		params, ok := matchFallbackRoute(rt.parts, reqParts)
		if !ok {
			continue
		}
		pathMatched = true
		if rt.method == "*" || rt.method == method || (method == http.MethodHead && rt.method == http.MethodGet) {
			SetTransportParams(t, params)
			SetTransportRoutePattern(t, rt.pattern)
			r.dispatch(wrapHandlerChain(rt.handler, mws), t)
			return
		}
		allowed = append(allowed, rt.method)
	}

	for _, m := range mounts {
		if path == m.prefix || strings.HasPrefix(path, strings.TrimSuffix(m.prefix, "/")+"/") {
			SetTransportRoutePattern(t, m.prefix)
			r.dispatch(wrapHandlerChain(m.handler, mws), t)
			return
		}
	}

	if pathMatched {
		if len(allowed) > 0 {
			t.SetHeader("Allow", strings.Join(allowed, ", "))
		}
		if mna != nil {
			r.dispatch(wrapHandlerChain(mna, mws), t)
			return
		}
		t.SetStatusCode(http.StatusMethodNotAllowed)
		_, _ = t.WriteString("405 method not allowed")
		return
	}

	if nf != nil {
		r.dispatch(wrapHandlerChain(nf, mws), t)
		return
	}
	t.SetStatusCode(http.StatusNotFound)
	_, _ = t.WriteString("404 page not found")
}

type fallbackGroup struct {
	root        *fallbackRouter
	prefix      string
	middlewares []MiddlewareFunc[HandlerFunc]
}

func (g *fallbackGroup) Use(mws ...MiddlewareFunc[HandlerFunc]) {
	g.middlewares = append(g.middlewares, mws...)
}

func (g *fallbackGroup) With(mws ...MiddlewareFunc[HandlerFunc]) Router[HandlerFunc] {
	combined := append([]MiddlewareFunc[HandlerFunc](nil), g.middlewares...)
	combined = append(combined, mws...)
	return &fallbackGroup{root: g.root, prefix: g.prefix, middlewares: combined}
}

func (g *fallbackGroup) Prefix(pattern string, fn func(Router[HandlerFunc])) Router[HandlerFunc] {
	sub := &fallbackGroup{
		root:        g.root,
		prefix:      joinFallbackPrefix(g.prefix, pattern),
		middlewares: append([]MiddlewareFunc[HandlerFunc](nil), g.middlewares...),
	}
	if fn != nil {
		fn(sub)
	}
	return sub
}

func (g *fallbackGroup) Mount(pattern string, handler http.Handler) {
	if handler == nil {
		return
	}
	prefix := joinFallbackPrefix(g.prefix, pattern)
	h := wrapHandlerChain(WrapHTTP(http.StripPrefix(strings.TrimSuffix(prefix, "/"), handler)), g.middlewares)
	g.root.mu.Lock()
	g.root.mounts = append(g.root.mounts, fallbackMount{prefix: prefix, handler: h})
	g.root.mu.Unlock()
}

func (g *fallbackGroup) Handle(pattern string, h HandlerFunc) {
	g.root.Handle(joinFallbackPrefix(g.prefix, pattern), wrapHandlerChain(h, g.middlewares))
}
func (g *fallbackGroup) Method(method, pattern string, h HandlerFunc) {
	g.root.Method(method, joinFallbackPrefix(g.prefix, pattern), wrapHandlerChain(h, g.middlewares))
}
func (g *fallbackGroup) Get(pattern string, h HandlerFunc)     { g.Method(http.MethodGet, pattern, h) }
func (g *fallbackGroup) Post(pattern string, h HandlerFunc)    { g.Method(http.MethodPost, pattern, h) }
func (g *fallbackGroup) Put(pattern string, h HandlerFunc)     { g.Method(http.MethodPut, pattern, h) }
func (g *fallbackGroup) Patch(pattern string, h HandlerFunc)   { g.Method(http.MethodPatch, pattern, h) }
func (g *fallbackGroup) Delete(pattern string, h HandlerFunc)  { g.Method(http.MethodDelete, pattern, h) }
func (g *fallbackGroup) Options(pattern string, h HandlerFunc) { g.Method(http.MethodOptions, pattern, h) }
func (g *fallbackGroup) NotFound(h HandlerFunc)                { g.root.NotFound(h) }
func (g *fallbackGroup) MethodNotAllowed(h HandlerFunc)        { g.root.MethodNotAllowed(h) }
func (g *fallbackGroup) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	g.root.ServeHTTP(w, req)
}

func wrapHandlerChain(h HandlerFunc, mws []MiddlewareFunc[HandlerFunc]) HandlerFunc {
	wrapped := h
	for i := len(mws) - 1; i >= 0; i-- {
		wrapped = mws[i](wrapped)
	}
	return wrapped
}

func normalizeFallbackPrefix(p string) string {
	if p == "" || p == "/" {
		return "/"
	}
	return "/" + strings.Trim(p, "/")
}

func joinFallbackPrefix(base, p string) string {
	b := strings.TrimSuffix(base, "/")
	s := strings.TrimPrefix(p, "/")
	if b == "" && s == "" {
		return "/"
	}
	if s == "" {
		return b
	}
	return b + "/" + s
}

func splitFallbackSegments(p string) []string {
	trimmed := strings.Trim(p, "/")
	if trimmed == "" {
		return nil
	}
	return strings.Split(trimmed, "/")
}

func matchFallbackRoute(patternParts, reqParts []string) (map[string]string, bool) {
	var params map[string]string
	for i, pat := range patternParts {
		if pat == "*" {
			if params == nil {
				params = make(map[string]string)
			}
			params["*"] = strings.Join(reqParts[i:], "/")
			return params, true
		}
		if i >= len(reqParts) {
			return nil, false
		}
		if strings.HasPrefix(pat, "{") && strings.HasSuffix(pat, "}") {
			name := pat[1 : len(pat)-1]
			if colon := strings.IndexByte(name, ':'); colon != -1 {
				name = name[:colon]
			}
			if params == nil {
				params = make(map[string]string)
			}
			params[name] = reqParts[i]
			continue
		}
		if pat != reqParts[i] {
			return nil, false
		}
	}
	if len(patternParts) != len(reqParts) {
		return nil, false
	}
	return params, true
}

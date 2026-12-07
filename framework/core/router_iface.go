package core

import (
	"net/http"
	"strings"
	"sync"
)

// MethodQuery is the HTTP QUERY method.
const MethodQuery = "QUERY"

// MiddlewareFunc wraps a handler of type H to provide pre/post request interception.
type MiddlewareFunc[H any] func(H) H

// DispatchFunc invokes a matched handler H for an incoming Transport request.
type DispatchFunc[H any] func(H, Transport)

// RouteInfo describes a registered HTTP method, pattern, and declared parameter types.
type RouteInfo struct {
	Method     string
	Pattern    string
	ParamTypes map[string]string
}

// Router defines the generic routing contract for Bourbon applications.
type Router[H any] interface {
	Use(middlewares ...MiddlewareFunc[H])
	With(middlewares ...MiddlewareFunc[H]) Router[H]

	Group(fn func(r Router[H])) Router[H]
	Route(pattern string, fn func(r Router[H])) Router[H]
	Mount(pattern string, handler http.Handler)

	Handle(pattern string, handler H)
	HandleFunc(pattern string, h H)
	Method(method, pattern string, handler H)
	MethodFunc(method, pattern string, h H)

	Connect(pattern string, h H)
	Delete(pattern string, h H)
	Get(pattern string, h H)
	Head(pattern string, h H)
	Options(pattern string, h H)
	Patch(pattern string, h H)
	Post(pattern string, h H)
	Put(pattern string, h H)
	Query(pattern string, h H)
	Trace(pattern string, h H)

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
	handler http.Handler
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

func (r *fallbackRouter) Group(fn func(Router[HandlerFunc])) Router[HandlerFunc] {
	g := &fallbackGroup{root: r}
	if fn != nil {
		fn(g)
	}
	return g
}

func (r *fallbackRouter) Route(pattern string, fn func(Router[HandlerFunc])) Router[HandlerFunc] {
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
	r.mu.Lock()
	r.mounts = append(r.mounts, fallbackMount{prefix: normalizeFallbackPrefix(pattern), handler: handler})
	r.mu.Unlock()
}

func (r *fallbackRouter) Handle(pattern string, h HandlerFunc) {
	for _, m := range []string{
		http.MethodGet, http.MethodPost, http.MethodPut,
		http.MethodPatch, http.MethodDelete, http.MethodHead,
		http.MethodOptions, http.MethodTrace, http.MethodConnect, MethodQuery,
	} {
		r.Method(m, pattern, h)
	}
}

func (r *fallbackRouter) HandleFunc(pattern string, h HandlerFunc) { r.Handle(pattern, h) }

func (r *fallbackRouter) Method(method, pattern string, h HandlerFunc) {
	clean := normalizeFallbackPrefix(pattern)
	r.mu.Lock()
	r.routes = append(r.routes, fallbackRoute{
		method:  strings.ToUpper(method),
		pattern: clean,
		parts:   splitFallbackSegments(clean),
		handler: h,
	})
	r.mu.Unlock()
}

func (r *fallbackRouter) MethodFunc(method, pattern string, h HandlerFunc) {
	r.Method(method, pattern, h)
}

func (r *fallbackRouter) Connect(p string, h HandlerFunc) { r.Method(http.MethodConnect, p, h) }
func (r *fallbackRouter) Delete(p string, h HandlerFunc)  { r.Method(http.MethodDelete, p, h) }
func (r *fallbackRouter) Get(p string, h HandlerFunc)     { r.Method(http.MethodGet, p, h) }
func (r *fallbackRouter) Head(p string, h HandlerFunc)    { r.Method(http.MethodHead, p, h) }
func (r *fallbackRouter) Options(p string, h HandlerFunc) { r.Method(http.MethodOptions, p, h) }
func (r *fallbackRouter) Patch(p string, h HandlerFunc)   { r.Method(http.MethodPatch, p, h) }
func (r *fallbackRouter) Post(p string, h HandlerFunc)    { r.Method(http.MethodPost, p, h) }
func (r *fallbackRouter) Put(p string, h HandlerFunc)     { r.Method(http.MethodPut, p, h) }
func (r *fallbackRouter) Query(p string, h HandlerFunc)   { r.Method(MethodQuery, p, h) }
func (r *fallbackRouter) Trace(p string, h HandlerFunc)   { r.Method(http.MethodTrace, p, h) }
func (r *fallbackRouter) NotFound(h HandlerFunc)          { r.mu.Lock(); r.notFound = h; r.mu.Unlock() }
func (r *fallbackRouter) MethodNotAllowed(h HandlerFunc) {
	r.mu.Lock()
	r.methodNotAllowed = h
	r.mu.Unlock()
}
func (r *fallbackRouter) Compile() {}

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

	path := t.Path()
	for _, m := range mounts {
		if path == m.prefix || strings.HasPrefix(path, strings.TrimSuffix(m.prefix, "/")+"/") {
			h := WrapHTTP(http.StripPrefix(strings.TrimSuffix(m.prefix, "/"), m.handler))
			r.dispatch(wrapHandlerChain(h, mws), t)
			return
		}
	}

	method := strings.ToUpper(t.Method())
	reqParts := splitFallbackSegments(path)
	var pathMatched bool
	for _, rt := range routes {
		params, ok := matchFallbackRoute(rt.parts, reqParts)
		if !ok {
			continue
		}
		pathMatched = true
		if rt.method != method {
			continue
		}
		SetTransportParams(t, params)
		r.dispatch(wrapHandlerChain(rt.handler, mws), t)
		return
	}

	if pathMatched {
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

func (g *fallbackGroup) Group(fn func(Router[HandlerFunc])) Router[HandlerFunc] {
	sub := &fallbackGroup{
		root:        g.root,
		prefix:      g.prefix,
		middlewares: append([]MiddlewareFunc[HandlerFunc](nil), g.middlewares...),
	}
	if fn != nil {
		fn(sub)
	}
	return sub
}

func (g *fallbackGroup) Route(pattern string, fn func(Router[HandlerFunc])) Router[HandlerFunc] {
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
	g.root.Mount(joinFallbackPrefix(g.prefix, pattern), handler)
}

func (g *fallbackGroup) Handle(pattern string, h HandlerFunc) {
	g.root.Handle(joinFallbackPrefix(g.prefix, pattern), wrapHandlerChain(h, g.middlewares))
}
func (g *fallbackGroup) HandleFunc(pattern string, h HandlerFunc) { g.Handle(pattern, h) }
func (g *fallbackGroup) Method(method, pattern string, h HandlerFunc) {
	g.root.Method(method, joinFallbackPrefix(g.prefix, pattern), wrapHandlerChain(h, g.middlewares))
}
func (g *fallbackGroup) MethodFunc(method, pattern string, h HandlerFunc) {
	g.Method(method, pattern, h)
}
func (g *fallbackGroup) Connect(p string, h HandlerFunc) { g.Method(http.MethodConnect, p, h) }
func (g *fallbackGroup) Delete(p string, h HandlerFunc)  { g.Method(http.MethodDelete, p, h) }
func (g *fallbackGroup) Get(p string, h HandlerFunc)     { g.Method(http.MethodGet, p, h) }
func (g *fallbackGroup) Head(p string, h HandlerFunc)    { g.Method(http.MethodHead, p, h) }
func (g *fallbackGroup) Options(p string, h HandlerFunc) { g.Method(http.MethodOptions, p, h) }
func (g *fallbackGroup) Patch(p string, h HandlerFunc)   { g.Method(http.MethodPatch, p, h) }
func (g *fallbackGroup) Post(p string, h HandlerFunc)    { g.Method(http.MethodPost, p, h) }
func (g *fallbackGroup) Put(p string, h HandlerFunc)     { g.Method(http.MethodPut, p, h) }
func (g *fallbackGroup) Query(p string, h HandlerFunc)   { g.Method(MethodQuery, p, h) }
func (g *fallbackGroup) Trace(p string, h HandlerFunc)   { g.Method(http.MethodTrace, p, h) }
func (g *fallbackGroup) NotFound(h HandlerFunc)          { g.root.NotFound(h) }
func (g *fallbackGroup) MethodNotAllowed(h HandlerFunc)  { g.root.MethodNotAllowed(h) }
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

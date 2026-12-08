package router

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/ishubhamsingh2e/bourbon/framework/core"
)

// Engine is the native generic Radix Trie router for Bourbon applications with Chi-style semantics.
type Engine[H any] struct {
	mu                  sync.RWMutex
	tree                *Tree[H]
	routes              []RouteInfo
	namedRoutes         map[string]string
	middlewares         []MiddlewareFunc[H]
	mwGen               atomic.Uint64
	mwCount             atomic.Int64
	dispatchFn          DispatchFunc[H]
	notFound            H
	hasNotFound         bool
	methodNotAllowed    H
	hasMethodNotAllowed bool
}

// New initializes a generic Bourbon Router engine using dispatch to execute matched handlers.
func New[H any](dispatch DispatchFunc[H]) *Engine[H] {
	if dispatch == nil {
		panic("router: dispatch function cannot be nil")
	}
	e := &Engine[H]{
		tree:        NewTree[H](),
		namedRoutes: make(map[string]string),
		middlewares: make([]MiddlewareFunc[H], 0),
		dispatchFn:  dispatch,
	}
	e.mwGen.Store(1)
	return e
}

// NewHTTP initializes a standalone standard net/http router engine.
func NewHTTP() *Engine[http.HandlerFunc] {
	return New(func(h http.HandlerFunc, t core.Transport) {
		if st, ok := t.(*core.StdTransport); ok {
			req := st.Request()
			if rctx := TransportRouteContext(t); rctx != nil && req != nil {
				req = req.WithContext(WithRouteContext(req.Context(), rctx))
			}
			h(st.ResponseWriter(), req)
			return
		}
		if bridge, ok := t.(core.HTTPHandlerBridge); ok {
			bridge.ServeHTTPHandler(h)
			return
		}
		t.SetStatusCode(http.StatusInternalServerError)
		_, _ = t.WriteString("transport does not support http.HandlerFunc")
	})
}

// Use appends global middlewares to the router engine.
func (e *Engine[H]) Use(mw ...MiddlewareFunc[H]) {
	e.mu.Lock()
	e.middlewares = append(e.middlewares, mw...)
	e.mwCount.Store(int64(len(e.middlewares)))
	e.mwGen.Add(1)
	e.mu.Unlock()
}

// With creates an inline sub-router with additional middlewares attached.
func (e *Engine[H]) With(mw ...MiddlewareFunc[H]) Router[H] {
	return NewGroup(e, "", mw...)
}

// Prefix creates a sub-router scoped to pattern.
func (e *Engine[H]) Prefix(pattern string, fn func(r Router[H])) Router[H] {
	g := NewGroup(e, pattern)
	if fn != nil {
		fn(g)
	}
	return g
}

// Mount mounts an http.Handler onto the given path prefix, inheriting global middlewares.
func (e *Engine[H]) Mount(pattern string, handler http.Handler) {
	e.mountWithMW(pattern, handler, nil)
}

func (e *Engine[H]) mountWithMW(pattern string, handler http.Handler, mws []MiddlewareFunc[H]) {
	if handler == nil {
		return
	}
	cleanPrefix := "/" + strings.Trim(pattern, "/")
	if cleanPrefix == "/" {
		cleanPrefix = ""
	}
	stripped := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimPrefix(r.URL.Path, cleanPrefix)
		if p == "" || !strings.HasPrefix(p, "/") {
			p = "/" + p
		}
		r2 := new(http.Request)
		*r2 = *r
		urlCopy := *r.URL
		r2.URL = &urlCopy
		r2.URL.Path = p
		handler.ServeHTTP(w, r2)
	})

	var entry *routeEntry[H]
	var zero H
	switch any(zero).(type) {
	case core.HandlerFunc:
		h := any(core.WrapHTTP(stripped)).(H)
		if len(mws) > 0 {
			h = wrapMiddlewareChain(h, mws)
		}
		entry = &routeEntry[H]{handler: h, pattern: pattern}
	case http.HandlerFunc:
		h := any(http.HandlerFunc(stripped)).(H)
		if len(mws) > 0 {
			h = wrapMiddlewareChain(h, mws)
		}
		entry = &routeEntry[H]{handler: h, pattern: pattern}
	}
	e.tree.InsertMountEntry(pattern, handler, entry)
}

// NotFound sets a custom 404 handler.
func (e *Engine[H]) NotFound(h H) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.notFound = h
	e.hasNotFound = true
}

// MethodNotAllowed sets a custom 405 handler.
func (e *Engine[H]) MethodNotAllowed(h H) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.methodNotAllowed = h
	e.hasMethodNotAllowed = true
}

// Handle registers a handler for all HTTP methods on pattern.
func (e *Engine[H]) Handle(pattern string, handler H) {
	e.Method("*", pattern, handler)
}

// Method registers a handler for a specific HTTP method and pattern.
func (e *Engine[H]) Method(method, pattern string, handler H) {
	normMethod := strings.ToUpper(strings.TrimSpace(method))
	if normMethod == "" {
		normMethod = "*"
	}
	e.tree.Insert(normMethod, pattern, handler)

	info := RouteInfo{
		Method:     normMethod,
		Pattern:    pattern,
		ParamTypes: extractParamTypes(pattern),
	}
	if meta, ok := core.LookupTypedMeta(handler); ok {
		info.RequestType = meta.RequestType
		info.ResultType = meta.ResultType
	}
	e.mu.Lock()
	e.routes = append(e.routes, info)
	e.mu.Unlock()
}

// Get registers a handler for HTTP GET requests.
func (e *Engine[H]) Get(pattern string, handler H) { e.Method(http.MethodGet, pattern, handler) }

// Post registers a handler for HTTP POST requests.
func (e *Engine[H]) Post(pattern string, handler H) { e.Method(http.MethodPost, pattern, handler) }

// Put registers a handler for HTTP PUT requests.
func (e *Engine[H]) Put(pattern string, handler H) { e.Method(http.MethodPut, pattern, handler) }

// Patch registers a handler for HTTP PATCH requests.
func (e *Engine[H]) Patch(pattern string, handler H) { e.Method(http.MethodPatch, pattern, handler) }

// Delete registers a handler for HTTP DELETE requests.
func (e *Engine[H]) Delete(pattern string, handler H) {
	e.Method(http.MethodDelete, pattern, handler)
}

// Options registers a handler for HTTP OPTIONS requests.
func (e *Engine[H]) Options(pattern string, handler H) {
	e.Method(http.MethodOptions, pattern, handler)
}

func extractParamTypes(pattern string) map[string]string {
	var out map[string]string
	pos := 0
	for {
		seg, next, ok := nextSegment(pattern, pos)
		if !ok {
			break
		}
		pos = next
		_, nType, pName, pType, _ := parseSegment(seg)
		if (nType == nodeParam || nType == nodeCatchAll) && pName != "" {
			if out == nil {
				out = make(map[string]string)
			}
			out[pName] = pType
		}
	}
	return out
}

// Routes returns a snapshot of all registered route method and pattern pairs.
func (e *Engine[H]) Routes() []RouteInfo {
	e.mu.RLock()
	defer e.mu.RUnlock()
	out := make([]RouteInfo, len(e.routes))
	copy(out, e.routes)
	return out
}

// Name registers a named route pattern for reverse URL lookup.
func (e *Engine[H]) Name(routeName, pattern string) {
	if routeName == "" || pattern == "" {
		return
	}
	clean := "/" + strings.Trim(pattern, "/")
	e.mu.Lock()
	if e.namedRoutes == nil {
		e.namedRoutes = make(map[string]string)
	}
	e.namedRoutes[routeName] = clean
	e.mu.Unlock()
}

// RoutePattern returns the registered URL pattern for routeName.
func (e *Engine[H]) RoutePattern(routeName string) (string, bool) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	p, ok := e.namedRoutes[routeName]
	return p, ok
}

// Path builds a concrete URL path from a named route, escaping each parameter value.
func (e *Engine[H]) Path(routeName string, params map[string]string) (string, error) {
	pattern, ok := e.RoutePattern(routeName)
	if !ok {
		return "", fmt.Errorf("router: named route %q not found", routeName)
	}
	return BuildPath(pattern, params)
}

// BuildPath substitutes {key} and typed {key:type} placeholders in pattern with URL-escaped param values.
func BuildPath(pattern string, params map[string]string) (string, error) {
	var b strings.Builder
	b.Grow(len(pattern))
	for i := 0; i < len(pattern); {
		if pattern[i] == '{' {
			if endRel := strings.IndexByte(pattern[i:], '}'); endRel != -1 {
				token := pattern[i+1 : i+endRel]
				name := token
				if colon := strings.IndexByte(token, ':'); colon != -1 {
					name = strings.TrimSpace(token[:colon])
				}
				val, ok := params[name]
				if !ok {
					return "", fmt.Errorf("router: missing route parameter {%s} for pattern %q", token, pattern)
				}
				b.WriteString(url.PathEscape(val))
				i += endRel + 1
				continue
			}
		}
		b.WriteByte(pattern[i])
		i++
	}
	return b.String(), nil
}

func wrapMiddlewareChain[H any](h H, mws []MiddlewareFunc[H]) H {
	wrapped := h
	for i := len(mws) - 1; i >= 0; i-- {
		wrapped = mws[i](wrapped)
	}
	return wrapped
}

func (e *Engine[H]) wrapGlobal(h H, mws []MiddlewareFunc[H]) H {
	return wrapMiddlewareChain(h, mws)
}

func (e *Engine[H]) resolveHandler(entry *routeEntry[H]) H {
	if e.mwCount.Load() == 0 {
		return entry.handler
	}
	gen := e.mwGen.Load()
	if cr := entry.compiled.Load(); cr != nil && cr.gen == gen {
		return cr.handler
	}

	e.mu.Lock()
	gen = e.mwGen.Load()
	if cr := entry.compiled.Load(); cr != nil && cr.gen == gen {
		e.mu.Unlock()
		return cr.handler
	}
	compiled := e.wrapGlobal(entry.handler, e.middlewares)
	entry.compiled.Store(&compiledRoute[H]{gen: gen, handler: compiled})
	e.mu.Unlock()
	return compiled
}

// Compile pre-builds middleware-wrapped handlers for all registered routes.
func (e *Engine[H]) Compile() {
	if e.mwCount.Load() == 0 {
		return
	}
	e.tree.walkEntries(func(entry *routeEntry[H]) {
		_ = e.resolveHandler(entry)
	})
}

// ServeHTTP implements http.Handler, dispatching requests through the Radix Trie over core.StdTransport.
func (e *Engine[H]) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	e.ServeTransport(core.NewStdTransport(w, r, 0))
}

// ServeTransport handles incoming HTTP requests using the Radix Trie with lock-free cached global middlewares.
func (e *Engine[H]) ServeTransport(t core.Transport) {
	rctx := TransportRouteContext(t)
	method := t.Method()
	path := t.Path()

	if rctx != nil {
		res := e.tree.Search(method, path, &rctx.URLParams)
		if res.mountEntry != nil {
			rctx.RoutePattern = res.mountEntry.pattern
			rctx.RoutePath = path
			core.SetTransportRoutePattern(t, res.mountEntry.pattern)
			core.SetTransportParamLookup(t, rctx)
			e.dispatchFn(e.resolveHandler(res.mountEntry), t)
			return
		}
		if res.mountServer != nil {
			core.SetTransportRoutePattern(t, res.mountPrefix)
			serveMountedHandler(t, res.mountServer)
			return
		}
		if res.entry != nil {
			rctx.RoutePattern = res.entry.pattern
			rctx.RoutePath = path
			core.SetTransportRoutePattern(t, res.entry.pattern)
			core.SetTransportParamLookup(t, rctx)
			e.dispatchFn(e.resolveHandler(res.entry), t)
			return
		}
		e.dispatchMiss(res.hasRoute, res.allowed, t)
		return
	}

	var params RouteParams
	res := e.tree.Search(method, path, &params)

	if res.mountEntry != nil {
		core.SetTransportRoutePattern(t, res.mountEntry.pattern)
		if len(params.Keys) > 0 {
			dispatchWithRouteParams(t, &params, res.mountEntry.pattern, path, func() {
				e.dispatchFn(e.resolveHandler(res.mountEntry), t)
			})
			return
		}
		e.dispatchFn(e.resolveHandler(res.mountEntry), t)
		return
	}

	if res.mountServer != nil {
		core.SetTransportRoutePattern(t, res.mountPrefix)
		if len(params.Keys) > 0 {
			dispatchWithRouteParams(t, &params, "", "", func() {
				serveMountedHandler(t, res.mountServer)
			})
			return
		}
		serveMountedHandler(t, res.mountServer)
		return
	}

	if res.entry != nil {
		core.SetTransportRoutePattern(t, res.entry.pattern)
		if len(params.Keys) > 0 {
			dispatchWithRouteParams(t, &params, res.entry.pattern, path, func() {
				e.dispatchFn(e.resolveHandler(res.entry), t)
			})
			return
		}
		e.dispatchFn(e.resolveHandler(res.entry), t)
		return
	}

	e.dispatchMiss(res.hasRoute, res.allowed, t)
}

func dispatchWithRouteParams(t core.Transport, params *RouteParams, pattern, path string, fn func()) {
	pctx := acquireRouteContext()
	pctx.URLParams.Keys = append(pctx.URLParams.Keys, params.Keys...)
	pctx.URLParams.Values = append(pctx.URLParams.Values, params.Values...)
	pctx.RoutePattern = pattern
	pctx.RoutePath = path
	t.SetUserValue(routeCtxKey, pctx)
	core.SetTransportParamLookup(t, pctx)
	fn()
	t.SetUserValue(routeCtxKey, nil)
	releaseRouteContext(pctx)
}

func serveMountedHandler(t core.Transport, h http.Handler) {
	if st, ok := t.(*core.StdTransport); ok {
		h.ServeHTTP(st.ResponseWriter(), st.Request())
		return
	}
	if bridge, ok := t.(core.HTTPHandlerBridge); ok {
		bridge.ServeHTTPHandler(h)
		return
	}
	t.SetStatusCode(http.StatusInternalServerError)
	_, _ = t.WriteString("transport does not support mounted http.Handler")
}

func (e *Engine[H]) dispatchMiss(hasRoute bool, allowed []string, t core.Transport) {
	e.mu.RLock()
	mws := e.middlewares
	nf := e.notFound
	hasNF := e.hasNotFound
	mna := e.methodNotAllowed
	hasMNA := e.hasMethodNotAllowed
	e.mu.RUnlock()

	if hasRoute {
		if len(allowed) > 0 {
			t.SetHeader("Allow", strings.Join(allowed, ", "))
		}
		if hasMNA {
			e.dispatchFn(e.wrapGlobal(mna, mws), t)
			return
		}
		t.SetStatusCode(http.StatusMethodNotAllowed)
		_, _ = t.WriteString("405 method not allowed")
		return
	}

	if hasNF {
		e.dispatchFn(e.wrapGlobal(nf, mws), t)
		return
	}
	t.SetStatusCode(http.StatusNotFound)
	_, _ = t.WriteString("404 page not found")
}

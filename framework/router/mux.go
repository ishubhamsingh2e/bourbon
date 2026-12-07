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

// Group creates an inline route group with its own scoped middlewares.
func (e *Engine[H]) Group(fn func(r Router[H])) Router[H] {
	g := NewGroup(e, "")
	if fn != nil {
		fn(g)
	}
	return g
}

// Route creates a sub-router scoped to pattern.
func (e *Engine[H]) Route(pattern string, fn func(r Router[H])) Router[H] {
	g := NewGroup(e, pattern)
	if fn != nil {
		fn(g)
	}
	return g
}

// Mount mounts an http.Handler onto the given path prefix.
func (e *Engine[H]) Mount(pattern string, handler http.Handler) {
	e.tree.InsertMount(pattern, handler)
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

// Method registers a handler for a specific HTTP method.
func (e *Engine[H]) Method(method, pattern string, handler H) {
	e.tree.Insert(method, pattern, handler)
	info := RouteInfo{
		Method:     method,
		Pattern:    pattern,
		ParamTypes: extractParamTypes(pattern),
	}
	e.mu.Lock()
	e.routes = append(e.routes, info)
	e.mu.Unlock()
}

// MethodFunc registers a handler for a specific HTTP method.
func (e *Engine[H]) MethodFunc(method, pattern string, h H) {
	e.Method(method, pattern, h)
}

// Handle registers a handler for all standard HTTP methods.
func (e *Engine[H]) Handle(pattern string, handler H) {
	methods := []string{
		http.MethodGet, http.MethodPost, http.MethodPut,
		http.MethodPatch, http.MethodDelete, http.MethodHead,
		http.MethodOptions, http.MethodTrace, http.MethodConnect,
		MethodQuery,
	}
	ptypes := extractParamTypes(pattern)
	e.mu.Lock()
	for _, m := range methods {
		e.tree.Insert(m, pattern, handler)
		e.routes = append(e.routes, RouteInfo{Method: m, Pattern: pattern, ParamTypes: ptypes})
	}
	e.mu.Unlock()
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

// HandleFunc registers a handler for all standard HTTP methods.
func (e *Engine[H]) HandleFunc(pattern string, h H) {
	e.Handle(pattern, h)
}

// Connect registers a CONNECT route.
func (e *Engine[H]) Connect(pattern string, h H) {
	e.Method(http.MethodConnect, pattern, h)
}

// Delete registers a DELETE route.
func (e *Engine[H]) Delete(pattern string, h H) {
	e.Method(http.MethodDelete, pattern, h)
}

// Get registers a GET route.
func (e *Engine[H]) Get(pattern string, h H) {
	e.Method(http.MethodGet, pattern, h)
}

// Head registers a HEAD route.
func (e *Engine[H]) Head(pattern string, h H) {
	e.Method(http.MethodHead, pattern, h)
}

// Options registers an OPTIONS route.
func (e *Engine[H]) Options(pattern string, h H) {
	e.Method(http.MethodOptions, pattern, h)
}

// Patch registers a PATCH route.
func (e *Engine[H]) Patch(pattern string, h H) {
	e.Method(http.MethodPatch, pattern, h)
}

// Post registers a POST route.
func (e *Engine[H]) Post(pattern string, h H) {
	e.Method(http.MethodPost, pattern, h)
}

// Put registers a PUT route.
func (e *Engine[H]) Put(pattern string, h H) {
	e.Method(http.MethodPut, pattern, h)
}

// Query registers a QUERY route.
func (e *Engine[H]) Query(pattern string, h H) {
	e.Method(MethodQuery, pattern, h)
}

// Trace registers a TRACE route.
func (e *Engine[H]) Trace(pattern string, h H) {
	e.Method(http.MethodTrace, pattern, h)
}

func (e *Engine[H]) wrapGlobal(h H, mws []MiddlewareFunc[H]) H {
	wrapped := h
	for i := len(mws) - 1; i >= 0; i-- {
		wrapped = mws[i](wrapped)
	}
	return wrapped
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
		if res.mountServer != nil {
			serveMountedHandler(t, res.mountServer)
			return
		}
		if res.entry != nil {
			rctx.RoutePattern = res.entry.pattern
			rctx.RoutePath = path
			core.SetTransportParamLookup(t, rctx)
			e.dispatchFn(e.resolveHandler(res.entry), t)
			return
		}
		e.dispatchMiss(res.hasRoute, t)
		return
	}

	var params RouteParams
	res := e.tree.Search(method, path, &params)

	if res.mountServer != nil {
		if len(params.Keys) > 0 {
			pctx := acquireRouteContext()
			pctx.URLParams.Keys = append(pctx.URLParams.Keys, params.Keys...)
			pctx.URLParams.Values = append(pctx.URLParams.Values, params.Values...)
			t.SetUserValue(routeCtxKey, pctx)
			core.SetTransportParamLookup(t, pctx)
			serveMountedHandler(t, res.mountServer)
			t.SetUserValue(routeCtxKey, nil)
			releaseRouteContext(pctx)
			return
		}
		serveMountedHandler(t, res.mountServer)
		return
	}

	if res.entry != nil {
		if len(params.Keys) > 0 {
			pctx := acquireRouteContext()
			pctx.URLParams.Keys = append(pctx.URLParams.Keys, params.Keys...)
			pctx.URLParams.Values = append(pctx.URLParams.Values, params.Values...)
			pctx.RoutePattern = res.entry.pattern
			pctx.RoutePath = path
			t.SetUserValue(routeCtxKey, pctx)
			core.SetTransportParamLookup(t, pctx)
			e.dispatchFn(e.resolveHandler(res.entry), t)
			t.SetUserValue(routeCtxKey, nil)
			releaseRouteContext(pctx)
			return
		}
		e.dispatchFn(e.resolveHandler(res.entry), t)
		return
	}

	e.dispatchMiss(res.hasRoute, t)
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

func (e *Engine[H]) dispatchMiss(hasRoute bool, t core.Transport) {
	e.mu.RLock()
	mws := e.middlewares
	nf := e.notFound
	hasNF := e.hasNotFound
	mna := e.methodNotAllowed
	hasMNA := e.hasMethodNotAllowed
	e.mu.RUnlock()

	if hasRoute {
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

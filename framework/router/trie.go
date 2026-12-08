package router

import (
	"net/http"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
)

type nodeType uint8

const (
	nodeStatic nodeType = iota
	nodeParam
	nodeCatchAll
)

type compiledRoute[H any] struct {
	gen     uint64
	handler H
}

type routeEntry[H any] struct {
	handler  H
	pattern  string
	compiled atomic.Pointer[compiledRoute[H]]
}

type trieNode[H any] struct {
	segment     string
	paramName   string
	paramType   string
	regex       *regexp.Regexp
	nodeType    nodeType
	routes      map[string]*routeEntry[H]
	children    []*trieNode[H]
	mountServer http.Handler
	mountEntry  *routeEntry[H]
}

var namedParamPatterns = map[string]string{
	"int":     `-?[0-9]+`,
	"int64":   `-?[0-9]+`,
	"uint":    `[0-9]+`,
	"uint64":  `[0-9]+`,
	"float":   `-?[0-9]+(?:\.[0-9]+)?`,
	"float64": `-?[0-9]+(?:\.[0-9]+)?`,
	"bool":    `true|false|1|0`,
	"uuid":    `[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}`,
	"slug":    `[a-z0-9]+(?:-[a-z0-9]+)*`,
	"alpha":   `[a-zA-Z]+`,
	"alnum":   `[a-zA-Z0-9]+`,
	"string":  `[^/]+`,
}

var compiledParamTypes = func() map[string]*regexp.Regexp {
	out := make(map[string]*regexp.Regexp, len(namedParamPatterns))
	for k, pat := range namedParamPatterns {
		out[k] = regexp.MustCompile("^" + pat + "$")
	}
	return out
}()

func newTrieNode[H any](segment string, nType nodeType, paramName, paramType string, re *regexp.Regexp) *trieNode[H] {
	return &trieNode[H]{
		segment:   segment,
		nodeType:  nType,
		paramName: paramName,
		paramType: paramType,
		regex:     re,
		routes:    make(map[string]*routeEntry[H]),
		children:  make([]*trieNode[H], 0),
	}
}

// Tree represents the generic Radix Trie routing structure.
type Tree[H any] struct {
	mu   sync.RWMutex
	root *trieNode[H]
}

// NewTree initializes an empty generic Radix Trie.
func NewTree[H any]() *Tree[H] {
	return &Tree[H]{
		root: newTrieNode[H]("", nodeStatic, "", "", nil),
	}
}

func parseSegment(seg string) (string, nodeType, string, string, *regexp.Regexp) {
	if strings.HasPrefix(seg, "{") && strings.HasSuffix(seg, "}") {
		raw := strings.TrimSuffix(strings.TrimPrefix(seg, "{"), "}")
		if idx := strings.Index(raw, ":"); idx != -1 {
			paramName := strings.TrimSpace(raw[:idx])
			constraint := strings.TrimSpace(raw[idx+1:])
			if constraint == "*" {
				return seg, nodeCatchAll, paramName, "*", nil
			}
			if re, ok := compiledParamTypes[constraint]; ok {
				if constraint == "string" {
					return seg, nodeParam, paramName, "string", nil
				}
				return seg, nodeParam, paramName, constraint, re
			}
			if re, err := regexp.Compile("^" + constraint + "$"); err == nil {
				return seg, nodeParam, paramName, "regex:" + constraint, re
			}
			return seg, nodeParam, paramName, "string", nil
		}
		return seg, nodeParam, raw, "string", nil
	}
	if strings.HasPrefix(seg, ":") {
		return seg, nodeParam, seg[1:], "string", nil
	}
	if strings.HasPrefix(seg, "*") {
		param := seg[1:]
		if param == "" {
			param = "*"
		}
		return seg, nodeCatchAll, param, "*", nil
	}
	return seg, nodeStatic, "", "", nil
}

func (curr *trieNode[H]) findOrCreateChild(seg string) *trieNode[H] {
	raw, nType, paramName, paramType, re := parseSegment(seg)
	for _, c := range curr.children {
		if c.nodeType == nType && c.segment == raw {
			return c
		}
	}
	child := newTrieNode[H](raw, nType, paramName, paramType, re)
	curr.children = append(curr.children, child)
	return child
}

func nextSegment(path string, pos int) (seg string, next int, ok bool) {
	for pos < len(path) && path[pos] == '/' {
		pos++
	}
	if pos >= len(path) {
		return "", pos, false
	}
	end := strings.IndexByte(path[pos:], '/')
	if end == -1 {
		return path[pos:], len(path), true
	}
	return path[pos : pos+end], pos + end + 1, true
}

// Insert adds a route pattern and handler into the Radix Trie.
func (t *Tree[H]) Insert(method, pattern string, h H) {
	t.mu.Lock()
	defer t.mu.Unlock()

	curr := t.root
	pos := 0
	for {
		seg, next, ok := nextSegment(pattern, pos)
		if !ok {
			break
		}
		pos = next

		curr = curr.findOrCreateChild(seg)
		if curr.nodeType == nodeCatchAll {
			break
		}
	}

	curr.routes[strings.ToUpper(method)] = &routeEntry[H]{
		handler: h,
		pattern: pattern,
	}
}

// InsertMount mounts an http.Handler onto a prefix in the Radix Trie.
func (t *Tree[H]) InsertMount(pattern string, handler http.Handler) {
	t.InsertMountEntry(pattern, handler, nil)
}

// InsertMountEntry mounts an http.Handler and optional typed routeEntry onto a prefix in the Radix Trie.
func (t *Tree[H]) InsertMountEntry(pattern string, handler http.Handler, entry *routeEntry[H]) {
	t.mu.Lock()
	defer t.mu.Unlock()

	cleanPrefix := "/" + strings.Trim(pattern, "/")
	if cleanPrefix == "/" {
		cleanPrefix = ""
	}

	curr := t.root
	pos := 0
	for {
		seg, next, ok := nextSegment(pattern, pos)
		if !ok {
			break
		}
		pos = next
		curr = curr.findOrCreateChild(seg)
	}

	curr.mountServer = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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
	curr.mountEntry = entry
}

type matchResult[H any] struct {
	entry       *routeEntry[H]
	hasRoute    bool
	mountServer http.Handler
	mountEntry  *routeEntry[H]
	mountPrefix string
	allowed     []string
}

// Search queries the Radix Trie without allocating maps, writing extracted URL parameters into params.
func (t *Tree[H]) Search(method, path string, params *RouteParams) matchResult[H] {
	t.mu.RLock()
	defer t.mu.RUnlock()

	return t.searchNode(t.root, path, 0, method, params)
}

func (t *Tree[H]) walkEntries(fn func(*routeEntry[H])) {
	t.mu.RLock()
	defer t.mu.RUnlock()
	t.walkNodeEntries(t.root, fn)
}

func (t *Tree[H]) walkNodeEntries(n *trieNode[H], fn func(*routeEntry[H])) {
	if n == nil {
		return
	}
	for _, e := range n.routes {
		fn(e)
	}
	for _, child := range n.children {
		t.walkNodeEntries(child, fn)
	}
}

func (t *Tree[H]) searchNode(curr *trieNode[H], path string, pos int, method string, params *RouteParams) matchResult[H] {
	seg, next, ok := nextSegment(path, pos)
	if !ok {
		if res := lookupNodeRoute(curr.routes, method); res.hasRoute {
			return res
		}
		if curr.mountServer != nil || curr.mountEntry != nil {
			return matchResult[H]{
				mountServer: curr.mountServer,
				mountEntry:  curr.mountEntry,
				mountPrefix: curr.segment,
				hasRoute:    true,
			}
		}
		return matchResult[H]{hasRoute: false}
	}

	for _, child := range curr.children {
		if child.nodeType == nodeStatic && child.segment == seg {
			res := t.searchNode(child, path, next, method, params)
			if res.hasRoute {
				return res
			}
		}
	}

	for _, child := range curr.children {
		if child.nodeType == nodeParam {
			if child.regex != nil && !child.regex.MatchString(seg) {
				continue
			}
			origLen := len(params.Keys)
			params.Add(child.paramName, seg)
			res := t.searchNode(child, path, next, method, params)
			if res.hasRoute {
				return res
			}
			params.Keys = params.Keys[:origLen]
			params.Values = params.Values[:origLen]
		}
	}

	for _, child := range curr.children {
		if child.nodeType == nodeCatchAll {
			// Remainder starting at first byte of seg
			segStart := next - len(seg) - 1
			if next == len(path) && !strings.HasSuffix(path, "/") {
				segStart = len(path) - len(seg)
			}
			if segStart < 0 {
				segStart = 0
			}
			remaining := strings.TrimRight(path[segStart:], "/")
			params.Add(child.paramName, remaining)
			if child.mountServer != nil || child.mountEntry != nil {
				return matchResult[H]{
					mountServer: child.mountServer,
					mountEntry:  child.mountEntry,
					mountPrefix: child.segment,
					hasRoute:    true,
				}
			}
			if len(child.routes) > 0 {
				return lookupNodeRoute(child.routes, method)
			}
		}
	}

	if curr.mountServer != nil || curr.mountEntry != nil {
		return matchResult[H]{
			mountServer: curr.mountServer,
			mountEntry:  curr.mountEntry,
			mountPrefix: curr.segment,
			hasRoute:    true,
		}
	}

	return matchResult[H]{hasRoute: false}
}

func lookupNodeRoute[H any](routes map[string]*routeEntry[H], method string) matchResult[H] {
	if len(routes) == 0 {
		return matchResult[H]{hasRoute: false}
	}
	if entry, exists := routes[method]; exists {
		return matchResult[H]{entry: entry, hasRoute: true}
	}
	if method == http.MethodHead {
		if entry, exists := routes[http.MethodGet]; exists {
			return matchResult[H]{entry: entry, hasRoute: true}
		}
	}
	if entry, exists := routes["*"]; exists {
		return matchResult[H]{entry: entry, hasRoute: true}
	}
	allowed := make([]string, 0, len(routes))
	for m := range routes {
		if m != "*" {
			allowed = append(allowed, m)
		}
	}
	return matchResult[H]{hasRoute: true, allowed: allowed}
}

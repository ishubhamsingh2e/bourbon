// Package template provides a server-rendered multi-format template engine (HTML, XML, text, SVG) with recursive loading, layouts, and helpers.
package template

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"fmt"
	htmltmpl "html/template"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	texttmpl "text/template"
	"time"
)

// Engine implements view.Renderer and view.LayoutRenderer using Go's standard html/template and text/template engines.
type Engine struct {
	mu           sync.RWMutex
	fsys         fs.FS
	patterns     []string
	funcMap      map[string]any
	devMode      bool
	htmlCompiled *htmltmpl.Template
	textCompiled *texttmpl.Template
	knownNames   map[string]bool // true = html/template, false = text/template
	parents      map[string]string
}

var extendsDirectiveRe = regexp.MustCompile(`^\s*\{\{\s*extends\s+"([^"]+)"\s*\}\}\r?\n?`)

// NewFromDir constructs an Engine rooted at the filesystem directory rootDir.
func NewFromDir(rootDir, pattern string, devMode bool) *Engine {
	return New(os.DirFS(rootDir), pattern, devMode)
}

// New constructs an Engine and recursively compiles matching templates from fsys.
// pattern accepts comma-separated globs (e.g. "*.html,*.xml,*.txt"); empty defaults to "*.html,*.htm,*.xml,*.txt,*.svg,*.tmpl".
func New(fsys fs.FS, pattern string, devMode bool) *Engine {
	if strings.TrimSpace(pattern) == "" {
		pattern = "*.html,*.htm,*.xml,*.txt,*.svg,*.tmpl"
	}

	rawPats := strings.Split(pattern, ",")
	pats := make([]string, 0, len(rawPats))
	for _, p := range rawPats {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			pats = append(pats, trimmed)
		}
	}
	if len(pats) == 0 {
		pats = []string{"*.html"}
	}

	e := &Engine{
		fsys:       fsys,
		patterns:   pats,
		devMode:    devMode,
		funcMap:    defaultFuncMap(),
		knownNames: make(map[string]bool),
		parents:    make(map[string]string),
	}

	_ = e.Reload()
	return e
}

func defaultFuncMap() map[string]any {
	return map[string]any{
		"safeHTML": func(s string) htmltmpl.HTML { return htmltmpl.HTML(s) },
		"safeJS":   func(s string) htmltmpl.JS { return htmltmpl.JS(s) },
		"safeCSS":  func(s string) htmltmpl.CSS { return htmltmpl.CSS(s) },
		"safeURL":  func(s string) htmltmpl.URL { return htmltmpl.URL(s) },
		"lower":    strings.ToLower,
		"upper":    strings.ToUpper,
		"trim":     strings.TrimSpace,
		"replace":  strings.ReplaceAll,
		"contains": strings.Contains,
		"join":     strings.Join,
		"default": func(fallback, val any) any {
			if val == nil || val == "" || val == 0 || val == false {
				return fallback
			}
			return val
		},
		"json": func(v any) (htmltmpl.JS, error) {
			b, err := json.Marshal(v)
			if err != nil {
				return "", err
			}
			return htmltmpl.JS(b), nil
		},
		"formatDate": func(layout string, t time.Time) string {
			if layout == "" {
				layout = time.RFC3339
			}
			return t.Format(layout)
		},
		"xmlHeader": func() string {
			return xml.Header
		},
		"xmlEscape": func(s string) string {
			var b bytes.Buffer
			_ = xml.EscapeText(&b, []byte(s))
			return b.String()
		},
		"content": func() htmltmpl.HTML { return "" },
	}
}

// AddFunc registers a custom template helper function.
func (e *Engine) AddFunc(name string, fn any) *Engine {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.funcMap[name] = fn
	_ = e.reloadInternal()
	return e
}

// AddFuncs registers multiple custom template helper functions.
func (e *Engine) AddFuncs(funcMap htmltmpl.FuncMap) *Engine {
	e.mu.Lock()
	defer e.mu.Unlock()
	for k, v := range funcMap {
		e.funcMap[k] = v
	}
	_ = e.reloadInternal()
	return e
}

// Reload recursively scans fsys and recompiles all matching HTML and text/XML templates.
func (e *Engine) Reload() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.reloadInternal()
}

func (e *Engine) reloadInternal() error {
	if e.fsys == nil {
		return nil
	}

	hRoot := htmltmpl.New("bourbon_html").Funcs(htmltmpl.FuncMap(e.funcMap))
	tRoot := texttmpl.New("bourbon_text").Funcs(texttmpl.FuncMap(e.funcMap))
	known := make(map[string]bool)
	parents := make(map[string]string)

	err := fs.WalkDir(e.fsys, ".", func(rel string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() || !e.matchesAny(rel) {
			return nil
		}

		raw, readErr := fs.ReadFile(e.fsys, rel)
		if readErr != nil {
			return readErr
		}

		slashRel := filepath.ToSlash(rel)
		src := string(raw)
		if m := extendsDirectiveRe.FindStringSubmatch(src); len(m) == 2 {
			parents[slashRel] = filepath.ToSlash(m[1])
			src = extendsDirectiveRe.ReplaceAllString(src, "")
		}
		if isHTMLTemplate(slashRel) {
			if _, parseErr := hRoot.New(slashRel).Parse(src); parseErr != nil {
				return fmt.Errorf("template: parse HTML %q: %w", slashRel, parseErr)
			}
			known[slashRel] = true
		} else {
			if _, parseErr := tRoot.New(slashRel).Parse(src); parseErr != nil {
				return fmt.Errorf("template: parse text/xml %q: %w", slashRel, parseErr)
			}
			known[slashRel] = false
		}
		return nil
	})
	if err != nil {
		return err
	}

	e.htmlCompiled = hRoot
	e.textCompiled = tRoot
	e.knownNames = known
	e.parents = parents
	return nil
}

func (e *Engine) matchesAny(rel string) bool {
	base := path.Base(filepath.ToSlash(rel))
	for _, pat := range e.patterns {
		if ok, _ := path.Match(pat, base); ok {
			return true
		}
		if ok, _ := path.Match(pat, filepath.ToSlash(rel)); ok {
			return true
		}
	}
	return false
}

func isHTMLTemplate(name string) bool {
	ext := strings.ToLower(path.Ext(name))
	return ext == ".html" || ext == ".htm"
}

// HasTemplate reports whether name exists in the compiled template set.
func (e *Engine) HasTemplate(name string) bool {
	if e.devMode {
		_ = e.Reload()
	}
	e.mu.RLock()
	defer e.mu.RUnlock()
	_, ok := e.knownNames[filepath.ToSlash(name)]
	return ok
}

// Render executes the named HTML, XML, or text template with data into w.
func (e *Engine) Render(w io.Writer, name string, data any) error {
	if e.devMode {
		_ = e.Reload()
	}

	slashName := filepath.ToSlash(name)
	e.mu.RLock()
	parent, hasParent := e.parents[slashName]
	e.mu.RUnlock()

	if hasParent {
		return e.RenderWithLayout(w, parent, slashName, data)
	}
	return e.renderDirect(w, slashName, data)
}

func (e *Engine) renderDirect(w io.Writer, slashName string, data any) error {
	e.mu.RLock()
	isHTML, ok := e.knownNames[slashName]
	hRoot := e.htmlCompiled
	tRoot := e.textCompiled
	e.mu.RUnlock()

	if !ok {
		if hRoot != nil {
			if cloned, err := hRoot.Clone(); err == nil {
				if t := cloned.Lookup(slashName); t != nil {
					return t.Execute(w, data)
				}
			}
		}
		if tRoot != nil {
			if cloned, err := tRoot.Clone(); err == nil {
				if t := cloned.Lookup(slashName); t != nil {
					return t.Execute(w, data)
				}
			}
		}
		return fmt.Errorf("template: view %q not found", slashName)
	}

	if isHTML {
		cloned, err := hRoot.Clone()
		if err != nil {
			return err
		}
		t := cloned.Lookup(slashName)
		if t == nil {
			return fmt.Errorf("template: view %q not found", slashName)
		}
		return t.Execute(w, data)
	}

	cloned, err := tRoot.Clone()
	if err != nil {
		return err
	}
	t := cloned.Lookup(slashName)
	if t == nil {
		return fmt.Errorf("template: view %q not found", slashName)
	}
	return t.Execute(w, data)
}

// RenderWithLayout executes name first and injects its rendered output as `{{content}}` (and `.Content`) inside layout.
func (e *Engine) RenderWithLayout(w io.Writer, layout, name string, data any) error {
	if layout == "" {
		return e.Render(w, name, data)
	}
	if e.devMode {
		_ = e.Reload()
	}

	var body bytes.Buffer
	if err := e.renderDirect(&body, filepath.ToSlash(name), data); err != nil {
		return err
	}

	slashLayout := filepath.ToSlash(layout)
	e.mu.RLock()
	isHTML, ok := e.knownNames[slashLayout]
	hRoot := e.htmlCompiled
	tRoot := e.textCompiled
	e.mu.RUnlock()

	if !ok {
		return fmt.Errorf("template: layout %q not found", layout)
	}

	payload := layoutPayload(data, body.String(), isHTML)

	if isHTML {
		cloned, err := hRoot.Clone()
		if err != nil {
			return err
		}
		cloned.Funcs(htmltmpl.FuncMap{
			"content": func() htmltmpl.HTML { return htmltmpl.HTML(body.String()) },
		})
		t := cloned.Lookup(slashLayout)
		if t == nil {
			return fmt.Errorf("template: layout %q not found", layout)
		}
		return t.Execute(w, payload)
	}

	cloned, err := tRoot.Clone()
	if err != nil {
		return err
	}
	cloned.Funcs(texttmpl.FuncMap{
		"content": func() string { return body.String() },
	})
	t := cloned.Lookup(slashLayout)
	if t == nil {
		return fmt.Errorf("template: layout %q not found", layout)
	}
	return t.Execute(w, payload)
}

func layoutPayload(data any, renderedBody string, asHTML bool) any {
	if m, ok := data.(map[string]any); ok {
		cloned := make(map[string]any, len(m)+1)
		for k, v := range m {
			cloned[k] = v
		}
		if asHTML {
			cloned["Content"] = htmltmpl.HTML(renderedBody)
		} else {
			cloned["Content"] = renderedBody
		}
		return cloned
	}
	if asHTML {
		return struct {
			Content htmltmpl.HTML
			Data    any
		}{Content: htmltmpl.HTML(renderedBody), Data: data}
	}
	return struct {
		Content string
		Data    any
	}{Content: renderedBody, Data: data}
}

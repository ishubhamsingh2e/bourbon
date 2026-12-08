package template_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/ishubhamsingh2e/bourbon/adapters/stdlib/template"
	"github.com/ishubhamsingh2e/bourbon/framework/core"
	"github.com/ishubhamsingh2e/bourbon/framework/view"
)

func TestOpenWithDirDefaultLayoutAndRenderString(t *testing.T) {
	fsys := fstest.MapFS{
		"templates/layouts/base.html": &fstest.MapFile{
			Data: []byte(`<html><title>{{.AppName}}</title><body>{{content}}</body></html>`),
		},
		"templates/layouts/print.html": &fstest.MapFile{
			Data: []byte(`<print>{{content}}</print>`),
		},
		"templates/pages/home.html": &fstest.MapFile{
			Data: []byte(`<h1>{{shout .User}}</h1>`),
		},
	}

	eng, err := template.Open(fsys,
		template.WithDir("templates"),
		template.WithDefaultLayout("layouts/base.html"),
		template.WithFuncs(map[string]any{"shout": strings.ToUpper}),
	)
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}

	var _ view.StringRenderer = eng

	rendered, err := eng.RenderString("pages/home.html", map[string]any{"AppName": "Bourbon", "User": "alice"})
	if err != nil {
		t.Fatalf("RenderString failed: %v", err)
	}
	if rendered != "<html><title>Bourbon</title><body><h1>ALICE</h1></body></html>" {
		t.Fatalf("unexpected RenderString output: %q", rendered)
	}

	// Verify core.WithSharedView + c.ShareView + c.ViewLayout
	app := core.New(
		core.WithRenderer(eng),
		core.WithSharedView(map[string]any{"AppName": "BourbonApp"}),
	)
	app.Router().Get("/print", func(c *core.Context) error {
		c.ShareView("User", "bob")
		return c.ViewLayout(http.StatusOK, "layouts/print.html", "pages/home.html", nil)
	})

	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/print", nil))
	if rec.Code != http.StatusOK || rec.Body.String() != "<print><h1>BOB</h1></print>" {
		t.Fatalf("ViewLayout mismatch: code=%d body=%q", rec.Code, rec.Body.String())
	}
}

func TestOpenReturnsParseError(t *testing.T) {
	fsys := fstest.MapFS{
		"templates/bad.html": &fstest.MapFile{Data: []byte(`{{if .Broken}}`)},
	}
	if _, err := template.Open(fsys, template.WithDir("templates")); err == nil {
		t.Fatalf("expected Open to return parse error for invalid template")
	}
}

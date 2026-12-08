package template

import (
	"bytes"
	"strings"
	"testing"
	"testing/fstest"
)

func TestTemplateEngineRendering(t *testing.T) {
	mockFS := fstest.MapFS{
		"index.html": &fstest.MapFile{
			Data: []byte(`<h1>Hello {{.Name | upper}}</h1>`),
		},
		"about.html": &fstest.MapFile{
			Data: []byte(`<p>{{customFunc .Message}}</p>`),
		},
	}

	engine := New(mockFS, "*.html", false)
	engine.AddFunc("customFunc", func(s string) string {
		return "Custom: " + s
	})

	// 1. Render index.html
	var buf1 bytes.Buffer
	err := engine.Render(&buf1, "index.html", map[string]any{"Name": "bourbon"})
	if err != nil {
		t.Fatalf("Render index.html failed: %v", err)
	}

	if !strings.Contains(buf1.String(), "<h1>Hello BOURBON</h1>") {
		t.Errorf("rendered output mismatch: %s", buf1.String())
	}

	// 2. Render about.html with customFunc
	var buf2 bytes.Buffer
	err = engine.Render(&buf2, "about.html", map[string]any{"Message": "Framework"})
	if err != nil {
		t.Fatalf("Render about.html failed: %v", err)
	}

	if !strings.Contains(buf2.String(), "<p>Custom: Framework</p>") {
		t.Errorf("rendered output mismatch: %s", buf2.String())
	}

	// 3. View not found
	var buf3 bytes.Buffer
	err = engine.Render(&buf3, "missing.html", nil)
	if err == nil {
		t.Errorf("expected error for missing view, got nil")
	}
}

func TestRecursiveMultiFormatAndLayouts(t *testing.T) {
	fsys := fstest.MapFS{
		"layouts/base.html": &fstest.MapFile{
			Data: []byte(`<!doctype html><html><title>{{default "Bourbon" .Title}}</title><body>{{content}}</body></html>`),
		},
		"pages/post.html": &fstest.MapFile{
			Data: []byte(`<h1>{{.Heading}}</h1>`),
		},
		"feeds/posts.xml": &fstest.MapFile{
			Data: []byte(`{{xmlHeader}}<posts><item>{{xmlEscape .Heading}}</item></posts>`),
		},
	}

	engine := New(fsys, "", false)
	if !engine.HasTemplate("pages/post.html") || !engine.HasTemplate("feeds/posts.xml") {
		t.Fatalf("expected recursive nested HTML and XML templates to be indexed")
	}

	var htmlOut bytes.Buffer
	err := engine.RenderWithLayout(&htmlOut, "layouts/base.html", "pages/post.html", map[string]any{
		"Heading": "<script>Safe</script>",
	})
	if err != nil {
		t.Fatalf("RenderWithLayout failed: %v", err)
	}
	if !strings.Contains(htmlOut.String(), "<title>Bourbon</title>") || !strings.Contains(htmlOut.String(), "&lt;script&gt;Safe&lt;/script&gt;") {
		t.Fatalf("unexpected wrapped HTML output: %s", htmlOut.String())
	}

	var xmlOut bytes.Buffer
	if err := engine.Render(&xmlOut, "feeds/posts.xml", map[string]any{"Heading": "Go & XML"}); err != nil {
		t.Fatalf("Render XML failed: %v", err)
	}
	if !strings.HasPrefix(xmlOut.String(), "<?xml version=") || !strings.Contains(xmlOut.String(), "Go &amp; XML") {
		t.Fatalf("unexpected XML output: %s", xmlOut.String())
	}
}

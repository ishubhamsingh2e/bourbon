package core_test

import (
	"bytes"
	"fmt"
	"html"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ishubhamsingh2e/bourbon/framework/core"
)

type stubRenderer struct{}

func (stubRenderer) HasTemplate(name string) bool { return name == "pages/article.html" }
func (stubRenderer) Render(w io.Writer, _ string, data any) error {
	a := data.(xmlArticle)
	_, err := fmt.Fprintf(w, "<html><body><h1>%s</h1></body></html>", html.EscapeString(a.Title))
	return err
}
func (stubRenderer) RenderWithLayout(w io.Writer, _, name string, data any) error {
	return (stubRenderer{}).Render(w, name, data)
}

type bindDemoReq struct {
	ID      int           `path:"id"`
	Page    int           `query:"page" default:"2"`
	Tags    []string      `query:"tags"`
	TraceID string        `header:"X-Trace-ID"`
	Title   string        `json:"title" form:"title"`
	DueDate time.Time     `query:"due"`
	Window  time.Duration `query:"win" default:"5s"`
}

func (r *bindDemoReq) Validate() error {
	if r.ID <= 0 {
		return core.UnprocessableEntity("id must be positive")
	}
	return nil
}

type xmlArticle struct {
	ID    string `json:"id" xml:"id"`
	Title string `json:"title" xml:"title"`
}

func TestBindInputMultipartAndAccessors(t *testing.T) {
	uploadDir := t.TempDir()
	app := core.New(core.WithTrustedProxies("192.0.2.0/24"))
	app.Router().Handle("/orgs/{id}/items", func(c *core.Context) error {
		var in bindDemoReq
		if err := c.BindInput(&in); err != nil {
			return err
		}

		ip := c.ClientIP()
		idInt, _ := c.ParamInt("id")
		return c.JSON(http.StatusOK, map[string]any{
			"id":     idInt,
			"page":   in.Page,
			"tags":   in.Tags,
			"trace":  in.TraceID,
			"title":  in.Title,
			"due":    in.DueDate.Format("2006-01-02"),
			"win":    in.Window.String(),
			"ip":     ip,
			"qslice": c.QuerySlice("tags"),
		})
	})

	req, rec := newStdReq(http.MethodPost, "/orgs/7/items?tags=go,api&due=2026-12-05", []byte(`{"title":"Ship Utilities"}`), map[string]string{
		"Content-Type":    "application/json",
		"X-Trace-ID":      "tr-99",
		"X-Forwarded-For": "203.0.113.5, 10.0.0.1",
	})
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("BindInput failed: %d %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	for _, want := range []string{`"id":7`, `"page":2`, `"trace":"tr-99"`, `"title":"Ship Utilities"`, `"due":"2026-12-05"`, `"win":"5s"`, `"ip":"203.0.113.5"`} {
		if !strings.Contains(body, want) {
			t.Fatalf("missing %s in response:\n%s", want, body)
		}
	}

	app.Router().Handle("/upload", func(c *core.Context) error {
		fh, err := c.FormFile("file")
		if err != nil {
			return err
		}
		dest := filepath.Join(uploadDir, fh.Filename)
		if err := c.SaveUploadedFile(fh, dest); err != nil {
			return err
		}
		return c.Download(dest, "custom.txt")
	})

	var mb bytes.Buffer
	mw := multipart.NewWriter(&mb)
	fw, _ := mw.CreateFormFile("file", "note.txt")
	_, _ = fw.Write([]byte("uploaded body"))
	_ = mw.Close()

	reqUp, recUp := newStdReq(http.MethodPost, "/upload", mb.Bytes(), map[string]string{"Content-Type": mw.FormDataContentType()})
	app.ServeHTTP(recUp, reqUp)
	if recUp.Code != http.StatusOK ||
		!strings.Contains(recUp.Header().Get("Content-Disposition"), `filename="custom.txt"`) ||
		recUp.Body.String() != "uploaded body" {
		t.Fatalf("upload/download mismatch: code=%d hdr=%v body=%q", recUp.Code, recUp.Header(), recUp.Body.String())
	}
	if _, err := os.Stat(filepath.Join(uploadDir, "note.txt")); err != nil {
		t.Fatalf("saved uploaded file missing: %v", err)
	}
}

func TestRespondContentNegotiationAndAutoHeaders(t *testing.T) {
	app := core.New(core.WithRenderer(stubRenderer{}))

	app.Router().Handle("/articles/1", func(c *core.Context) error {
		return c.Respond(http.StatusOK, xmlArticle{ID: "1", Title: "Hello <World>"}, "pages/article.html")
	})

	reqJSON, recJSON := newStdReq(http.MethodGet, "/articles/1", nil, map[string]string{"Accept": "application/json"})
	app.ServeHTTP(recJSON, reqJSON)
	if !strings.Contains(recJSON.Header().Get("Content-Type"), "application/json") ||
		recJSON.Header().Get("Vary") != "Accept" ||
		recJSON.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("unexpected JSON headers: %v", recJSON.Header())
	}

	reqHTML, recHTML := newStdReq(http.MethodGet, "/articles/1", nil, map[string]string{"Accept": "text/html"})
	app.ServeHTTP(recHTML, reqHTML)
	if !strings.Contains(recHTML.Header().Get("Content-Type"), "text/html") ||
		!strings.Contains(recHTML.Body.String(), "<html><body><h1>Hello &lt;World&gt;</h1></body></html>") {
		t.Fatalf("unexpected HTML response: headers=%v body=%s", recHTML.Header(), recHTML.Body.String())
	}

	reqXML, recXML := newStdReq(http.MethodGet, "/articles/1", nil, map[string]string{"Accept": "application/xml"})
	app.ServeHTTP(recXML, reqXML)
	if !strings.Contains(recXML.Header().Get("Content-Type"), "application/xml") ||
		!strings.Contains(recXML.Body.String(), "<title>Hello &lt;World&gt;</title>") {
		t.Fatalf("unexpected XML response: headers=%v body=%s", recXML.Header(), recXML.Body.String())
	}
}

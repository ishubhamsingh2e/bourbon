package router

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ishubhamsingh2e/bourbon/framework/core"
)

func execStd(r *Engine[http.HandlerFunc], method, target string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	return rec
}

func TestDjangoStyleRoutingAndPatterns(t *testing.T) {
	r := NewHTTP()

	r.Handle("/", func(w http.ResponseWriter, req *http.Request) {
		_, _ = w.Write([]byte("welcome"))
	})

	r.Prefix("/articles", func(r Router[http.HandlerFunc]) {
		r.Handle("/", func(w http.ResponseWriter, req *http.Request) {
			switch req.Method {
			case http.MethodGet:
				_, _ = w.Write([]byte("list articles"))
			case http.MethodPost:
				w.WriteHeader(http.StatusCreated)
				_, _ = w.Write([]byte("created"))
			default:
				w.WriteHeader(http.StatusMethodNotAllowed)
				_, _ = w.Write([]byte("405 method not allowed"))
			}
		})
		r.Prefix("/{articleID}", func(r Router[http.HandlerFunc]) {
			r.Handle("/", func(w http.ResponseWriter, req *http.Request) {
				switch req.Method {
				case http.MethodGet:
					_, _ = w.Write([]byte("article:" + URLParam(req, "articleID")))
				case http.MethodDelete:
					_, _ = w.Write([]byte("deleted:" + URLParam(req, "articleID")))
				default:
					w.WriteHeader(http.StatusMethodNotAllowed)
				}
			})
		})
	})

	r.Handle("/files/*", func(w http.ResponseWriter, req *http.Request) {
		_, _ = w.Write([]byte("filepath:" + URLParam(req, "*")))
	})

	cases := []struct {
		method string
		target string
		code   int
		body   string
	}{
		{http.MethodGet, "/", http.StatusOK, "welcome"},
		{http.MethodGet, "/articles", http.StatusOK, "list articles"},
		{http.MethodPost, "/articles", http.StatusCreated, "created"},
		{http.MethodGet, "/articles/42", http.StatusOK, "article:42"},
		{http.MethodDelete, "/articles/42", http.StatusOK, "deleted:42"},
		{http.MethodGet, "/files/docs/readme.md", http.StatusOK, "filepath:docs/readme.md"},
		{http.MethodGet, "/missing", http.StatusNotFound, "404 page not found"},
		{http.MethodPut, "/articles", http.StatusMethodNotAllowed, "405 method not allowed"},
	}

	for _, tc := range cases {
		rec := execStd(r, tc.method, tc.target)
		if rec.Code != tc.code {
			t.Errorf("%s %s: expected %d, got %d", tc.method, tc.target, tc.code, rec.Code)
		}
		if got := strings.TrimSpace(rec.Body.String()); got != tc.body {
			t.Errorf("%s %s: expected %q, got %q", tc.method, tc.target, tc.body, got)
		}
	}
}

func TestMountAndMiddlewareScoping(t *testing.T) {
	r := NewHTTP()
	r.Use(func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, req *http.Request) {
			w.Header().Set("X-Global", "1")
			next(w, req)
		}
	})

	r.With(func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, req *http.Request) {
			w.Header().Set("X-Inline", "yes")
			next(w, req)
		}
	}).Handle("/inline", func(w http.ResponseWriter, req *http.Request) {
		_, _ = w.Write([]byte("ok"))
	})

	r.Mount("/legacy", http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		_, _ = w.Write([]byte("mounted:" + req.URL.Path))
	}))

	rec := execStd(r, http.MethodGet, "/inline")
	if rec.Header().Get("X-Global") != "1" || rec.Header().Get("X-Inline") != "yes" {
		t.Fatalf("missing middleware headers")
	}

	rec2 := execStd(r, http.MethodGet, "/legacy/hello")
	if rec2.Body.String() != "mounted:/hello" {
		t.Fatalf("mount mismatch: %q", rec2.Body.String())
	}
}

func TestMethodHandlersAndPrefixVersioning(t *testing.T) {
	app := NewApp()
	app.Router().Prefix("/api/v1", func(v1 core.Router[core.HandlerFunc]) {
		v1.Handle("/posts", Methods(MethodHandlers{
			Get: func(c *core.Context) error {
				return c.JSON(http.StatusOK, map[string]string{"action": "index"})
			},
			Post: func(c *core.Context) error {
				return c.JSON(http.StatusCreated, map[string]string{"action": "create"})
			},
		}))
	})

	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/posts", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"action":"index"`) {
		t.Fatalf("GET failed: %d %s", rec.Code, rec.Body.String())
	}

	rec405 := httptest.NewRecorder()
	app.ServeHTTP(rec405, httptest.NewRequest(http.MethodDelete, "/api/v1/posts", nil))
	if rec405.Code != http.StatusMethodNotAllowed || !strings.Contains(rec405.Header().Get("Allow"), "GET") {
		t.Fatalf("expected 405 with Allow header, got %d allow=%q", rec405.Code, rec405.Header().Get("Allow"))
	}
}

func TestCustomFallbacksAndErrors(t *testing.T) {
	r := NewHTTP()
	r.NotFound(func(w http.ResponseWriter, req *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte("custom 404"))
	})

	rec := execStd(r, http.MethodGet, "/not-found")
	if rec.Code != http.StatusNotFound || strings.TrimSpace(rec.Body.String()) != "custom 404" {
		t.Errorf("NotFound failed: code=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestNamedRoutesAndBuildPath(t *testing.T) {
	r := NewHTTP()
	r.Prefix("/api/v1", func(api Router[http.HandlerFunc]) {
		api.Prefix("/orgs/{org}", func(org Router[http.HandlerFunc]) {
			if g, ok := org.(*RouteGroup[http.HandlerFunc]); ok {
				g.Name("org.member", "/members/{id}")
			}
		})
	})

	p, err := r.Path("org.member", map[string]string{"org": "acme co", "id": "42"})
	if err != nil {
		t.Fatalf("r.Path failed: %v", err)
	}
	if p != "/api/v1/orgs/acme%20co/members/42" {
		t.Fatalf("unexpected built path: %q", p)
	}

	if _, err := r.Path("org.member", map[string]string{"org": "acme"}); err == nil {
		t.Fatalf("expected missing route param error")
	}
}

func TestQueryMethod(t *testing.T) {
	r := NewHTTP()
	r.Handle("/search", func(w http.ResponseWriter, req *http.Request) {
		_, _ = w.Write([]byte("query-ok"))
	})
	r.Prefix("/api", func(api Router[http.HandlerFunc]) {
		api.Handle("/items", func(w http.ResponseWriter, req *http.Request) {
			_, _ = w.Write([]byte("group-query-ok"))
		})
	})
	r.Handle("/any", func(w http.ResponseWriter, req *http.Request) {
		_, _ = w.Write([]byte("handle:" + req.Method))
	})

	for _, tc := range []struct {
		target string
		want   string
	}{
		{"/search", "query-ok"},
		{"/api/items", "group-query-ok"},
		{"/any", "handle:QUERY"},
	} {
		rec := execStd(r, MethodQuery, tc.target)
		if rec.Code != http.StatusOK || rec.Body.String() != tc.want {
			t.Fatalf("QUERY %s: got %d %q, want 200 %q", tc.target, rec.Code, rec.Body.String(), tc.want)
		}
	}
}

func TestVerbMethodsAllowHeaderAndMountMiddleware(t *testing.T) {
	app := NewApp()
	app.Use(func(next core.HandlerFunc) core.HandlerFunc {
		return func(c *core.Context) error {
			c.SetHeader("X-Global-MW", "true")
			return next(c)
		}
	})

	app.Router().Get("/items", func(c *core.Context) error {
		return c.Text(http.StatusOK, "list:"+c.RoutePattern())
	})
	app.Router().Post("/items", func(c *core.Context) error {
		return c.Text(http.StatusCreated, "created")
	})

	app.Router().Prefix("/admin", func(admin core.Router[core.HandlerFunc]) {
		admin.Use(func(next core.HandlerFunc) core.HandlerFunc {
			return func(c *core.Context) error {
				c.SetHeader("X-Group-MW", "admin")
				return next(c)
			}
		})
		admin.Mount("/panel", http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("panel:" + req.URL.Path))
		}))
	})

	// GET matches and populates RoutePattern
	recGet := httptest.NewRecorder()
	app.ServeHTTP(recGet, httptest.NewRequest(http.MethodGet, "/items", nil))
	if recGet.Code != http.StatusOK || recGet.Body.String() != "list:/items" {
		t.Fatalf("GET /items: got %d %q", recGet.Code, recGet.Body.String())
	}

	// HEAD falls back to GET
	recHead := httptest.NewRecorder()
	app.ServeHTTP(recHead, httptest.NewRequest(http.MethodHead, "/items", nil))
	if recHead.Code != http.StatusOK {
		t.Fatalf("HEAD /items: got %d", recHead.Code)
	}

	// DELETE returns 405 with Allow header
	rec405 := httptest.NewRecorder()
	app.ServeHTTP(rec405, httptest.NewRequest(http.MethodDelete, "/items", nil))
	if rec405.Code != http.StatusMethodNotAllowed {
		t.Fatalf("DELETE /items: got %d, want 405", rec405.Code)
	}
	allow := rec405.Header().Get("Allow")
	if !strings.Contains(allow, "GET") || !strings.Contains(allow, "POST") {
		t.Fatalf("expected Allow header with GET and POST, got %q", allow)
	}

	// Mount inherits both global and group middlewares
	recMount := httptest.NewRecorder()
	app.ServeHTTP(recMount, httptest.NewRequest(http.MethodGet, "/admin/panel/users", nil))
	if recMount.Code != http.StatusOK || recMount.Body.String() != "panel:/users" {
		t.Fatalf("Mount /admin/panel/users: got %d %q", recMount.Code, recMount.Body.String())
	}
	if recMount.Header().Get("X-Global-MW") != "true" || recMount.Header().Get("X-Group-MW") != "admin" {
		t.Fatalf("Mount missing middlewares: global=%q group=%q",
			recMount.Header().Get("X-Global-MW"), recMount.Header().Get("X-Group-MW"))
	}
}

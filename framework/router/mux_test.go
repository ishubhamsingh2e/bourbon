package router

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func execStd(r *Engine[http.HandlerFunc], method, target string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	return rec
}

type mockResourceController struct{}

func (m *mockResourceController) Index() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"action": "index"})
	}
}

func (m *mockResourceController) Show() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"action": "show", "id": URLParam(r, "id")})
	}
}

func (m *mockResourceController) Create() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]string{"action": "create"})
	}
}

func (m *mockResourceController) Update() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"action": "update", "id": URLParam(r, "id")})
	}
}

func (m *mockResourceController) Delete() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"action": "delete", "id": URLParam(r, "id")})
	}
}

func TestChiStyleRoutingAndPatterns(t *testing.T) {
	r := NewHTTP()

	r.Get("/", func(w http.ResponseWriter, req *http.Request) {
		_, _ = w.Write([]byte("welcome"))
	})

	r.Route("/articles", func(r Router[http.HandlerFunc]) {
		r.Get("/", func(w http.ResponseWriter, req *http.Request) {
			_, _ = w.Write([]byte("list articles"))
		})
		r.Post("/", func(w http.ResponseWriter, req *http.Request) {
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte("created"))
		})
		r.Route("/{articleID}", func(r Router[http.HandlerFunc]) {
			r.Get("/", func(w http.ResponseWriter, req *http.Request) {
				_, _ = w.Write([]byte("article:" + URLParam(req, "articleID")))
			})
			r.Delete("/", func(w http.ResponseWriter, req *http.Request) {
				_, _ = w.Write([]byte("deleted:" + URLParam(req, "articleID")))
			})
		})
	})

	r.Get("/files/*", func(w http.ResponseWriter, req *http.Request) {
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
	}).Get("/inline", func(w http.ResponseWriter, req *http.Request) {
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

func TestResourceAndVersion(t *testing.T) {
	r := NewHTTP()
	Version(r, "v1", func(v Router[http.HandlerFunc]) {
		Resource(v, "/posts", &mockResourceController{})
	})

	rec := execStd(r, http.MethodGet, "/api/v1/posts")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"action":"index"`) {
		t.Fatalf("resource index failed: %d %s", rec.Code, rec.Body.String())
	}
	rec2 := execStd(r, http.MethodGet, "/api/v1/posts/99")
	if !strings.Contains(rec2.Body.String(), `"id":"99"`) {
		t.Fatalf("resource show failed: %s", rec2.Body.String())
	}
}

func TestCustomFallbacksAndErrors(t *testing.T) {
	r := NewHTTP()
	r.NotFound(func(w http.ResponseWriter, req *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte("custom 404"))
	})
	r.MethodNotAllowed(func(w http.ResponseWriter, req *http.Request) {
		w.WriteHeader(http.StatusMethodNotAllowed)
		_, _ = w.Write([]byte("custom 405"))
	})
	r.Get("/exist", func(w http.ResponseWriter, req *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	rec := execStd(r, http.MethodGet, "/not-found")
	if rec.Code != http.StatusNotFound || strings.TrimSpace(rec.Body.String()) != "custom 404" {
		t.Errorf("NotFound failed: code=%d body=%s", rec.Code, rec.Body.String())
	}

	rec2 := execStd(r, http.MethodPost, "/exist")
	if rec2.Code != http.StatusMethodNotAllowed || strings.TrimSpace(rec2.Body.String()) != "custom 405" {
		t.Errorf("MethodNotAllowed failed: code=%d body=%s", rec2.Code, rec2.Body.String())
	}
}

func TestNamedRoutesAndBuildPath(t *testing.T) {
	r := NewHTTP()
	r.Route("/api/v1", func(api Router[http.HandlerFunc]) {
		api.Route("/orgs/{org}", func(org Router[http.HandlerFunc]) {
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
	r.Query("/search", func(w http.ResponseWriter, req *http.Request) {
		_, _ = w.Write([]byte("query-ok"))
	})
	r.Route("/api", func(api Router[http.HandlerFunc]) {
		api.Query("/items", func(w http.ResponseWriter, req *http.Request) {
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

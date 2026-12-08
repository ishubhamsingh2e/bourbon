package benchmarks

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/ishubhamsingh2e/bourbon/framework/router"
)

func BenchmarkRouterStaticMatching(b *testing.B) {
	r := router.NewHTTP()
	r.Handle("/healthz", func(w http.ResponseWriter, req *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})

	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	rec := httptest.NewRecorder()
	b.ReportAllocs()

	for b.Loop() {
		r.ServeHTTP(rec, req)
		rec.Body.Reset()
	}
}

func BenchmarkRouterParametricMatching(b *testing.B) {
	r := router.NewHTTP()
	r.Handle("/users/{id}", func(w http.ResponseWriter, req *http.Request) {
		id := router.URLParam(req, "id")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(id))
	})

	req := httptest.NewRequest(http.MethodGet, "/users/42", nil)
	rec := httptest.NewRecorder()
	b.ReportAllocs()

	for b.Loop() {
		r.ServeHTTP(rec, req)
		rec.Body.Reset()
	}
}

func BenchmarkRouterGroupMatching(b *testing.B) {
	r := router.NewHTTP()
	r.Prefix("/api/v1", func(api router.Router[http.HandlerFunc]) {
		api.Prefix("/organizations", func(orgs router.Router[http.HandlerFunc]) {
			orgs.Handle("/members/{memberId}", func(w http.ResponseWriter, req *http.Request) {
				memberID := router.URLParam(req, "memberId")
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(memberID))
			})
		})
	})

	req := httptest.NewRequest(http.MethodGet, "/api/v1/organizations/members/usr_99", nil)
	rec := httptest.NewRecorder()
	b.ReportAllocs()

	for b.Loop() {
		r.ServeHTTP(rec, req)
		rec.Body.Reset()
	}
}

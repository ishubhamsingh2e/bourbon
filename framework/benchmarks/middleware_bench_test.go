package benchmarks

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/ishubhamsingh2e/bourbon/framework/core"
	"github.com/ishubhamsingh2e/bourbon/framework/router"
)

func BenchmarkMiddlewarePipelineOverhead(b *testing.B) {
	app := router.NewApp()

	app.Use(router.RequestID())
	app.Use(router.Recovery())
	app.Use(router.CORS())
	app.Use(router.Timeout(5 * time.Second))

	app.Router().Handle("/benchmark", func(c *core.Context) error {
		return c.Text(http.StatusOK, "ok")
	})

	req := httptest.NewRequest(http.MethodGet, "/benchmark", nil)
	rec := httptest.NewRecorder()
	b.ReportAllocs()

	for b.Loop() {
		app.ServeHTTP(rec, req)
		rec.Body.Reset()
	}
}

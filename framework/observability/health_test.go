package observability

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ishubhamsingh2e/bourbon/framework/core"
)

func TestHealthCheckerLivenessAndReadiness(t *testing.T) {
	checker := NewHealthChecker()

	rec1 := httptest.NewRecorder()
	c1 := core.NewContext(rec1, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	_ = checker.Liveness()(c1)
	if rec1.Code != http.StatusOK {
		t.Errorf("Liveness code = %d, want 200", rec1.Code)
	}

	checker.AddCheck("db", func(ctx context.Context) error {
		return nil
	})

	rec2 := httptest.NewRecorder()
	c2 := core.NewContext(rec2, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	_ = checker.Readiness()(c2)
	if rec2.Code != http.StatusOK {
		t.Errorf("Readiness code = %d, want 200", rec2.Code)
	}
	if !strings.Contains(rec2.Body.String(), `"db":"up"`) {
		t.Errorf("Readiness body mismatch: %s", rec2.Body.String())
	}

	checker.AddCheck("cache", func(ctx context.Context) error {
		return errors.New("redis connection refused")
	})

	rec3 := httptest.NewRecorder()
	c3 := core.NewContext(rec3, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	_ = checker.Readiness()(c3)
	if rec3.Code != http.StatusServiceUnavailable {
		t.Errorf("Readiness failing code = %d, want 503", rec3.Code)
	}
	if !strings.Contains(rec3.Body.String(), "redis connection refused") {
		t.Errorf("Readiness failing body mismatch: %s", rec3.Body.String())
	}
}

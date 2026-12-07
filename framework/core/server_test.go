package core

import (
	"testing"
)

func TestDefaultStdHTTPServer(t *testing.T) {
	app := New()
	if err := app.ensureServer(); err != nil {
		t.Fatalf("ensureServer failed: %v", err)
	}
	if app.server == nil {
		t.Fatalf("expected default net/http server to be initialized")
	}
}

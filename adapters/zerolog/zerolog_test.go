package zerolog_test

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"testing"

	zerologadapter "github.com/ishubhamsingh2e/bourbon/adapters/zerolog"
	rzerolog "github.com/rs/zerolog"
)

func TestZerologSlogBridge(t *testing.T) {
	var buf bytes.Buffer
	zl := rzerolog.New(&buf).Level(rzerolog.InfoLevel)
	logger := zerologadapter.NewLogger(zl)

	logger.With(slog.String("service", "api")).WithGroup("http").Info("request handled",
		slog.String("method", "POST"),
		slog.Int("status", 201),
	)

	var entry map[string]any
	if err := json.Unmarshal(buf.Bytes(), &entry); err != nil {
		t.Fatalf("invalid json output %q: %v", buf.String(), err)
	}
	if entry["message"] != "request handled" {
		t.Fatalf("expected message 'request handled', got %v", entry["message"])
	}
	httpGroup, ok := entry["http"].(map[string]any)
	if !ok || httpGroup["method"] != "POST" {
		t.Fatalf("expected grouped attr http.method=POST, got %v", entry["http"])
	}
}

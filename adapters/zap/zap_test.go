package zap_test

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"testing"

	zapadapter "github.com/ishubhamsingh2e/bourbon/adapters/zap"
	uzap "go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

func TestZapSlogBridge(t *testing.T) {
	var buf bytes.Buffer
	core := zapcore.NewCore(
		zapcore.NewJSONEncoder(uzap.NewProductionEncoderConfig()),
		zapcore.AddSync(&buf),
		zapcore.InfoLevel,
	)
	logger := zapadapter.NewLogger(uzap.New(core))
	logger.WithGroup("http").Info("request handled", slog.String("method", "GET"), slog.Int("status", 200))

	var entry map[string]any
	if err := json.Unmarshal(buf.Bytes(), &entry); err != nil {
		t.Fatalf("invalid json output %q: %v", buf.String(), err)
	}
	if entry["msg"] != "request handled" {
		t.Fatalf("expected msg 'request handled', got %v", entry["msg"])
	}
	httpGroup, ok := entry["http"].(map[string]any)
	if !ok || httpGroup["method"] != "GET" {
		t.Fatalf("expected grouped attr http.method=GET, got %v", entry["http"])
	}
}

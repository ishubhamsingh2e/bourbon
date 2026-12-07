package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

type testEnvSettings struct {
	AppName string        `env:"TEST_APP_NAME,default=bourbon-app"`
	Port    int           `env:"TEST_PORT,default=8080"`
	Debug   bool          `env:"TEST_DEBUG,default=false"`
	Timeout time.Duration `env:"TEST_TIMEOUT,default=15s"`
}

func TestLoadEnvPrecedenceAndDefaults(t *testing.T) {
	dotEnv := filepath.Join(t.TempDir(), ".env")
	_ = os.WriteFile(dotEnv, []byte("TEST_APP_NAME=from-dotenv\nTEST_PORT=9090\n"), 0644)

	t.Setenv("TEST_PORT", "7070")
	t.Setenv("TEST_DEBUG", "true")

	var cfg testEnvSettings
	if err := LoadEnv(&cfg, dotEnv); err != nil {
		t.Fatalf("LoadEnv failed: %v", err)
	}

	if cfg.AppName != "from-dotenv" {
		t.Fatalf("expected AppName from dotenv, got %q", cfg.AppName)
	}
	if cfg.Port != 7070 {
		t.Fatalf("expected OS env Port=7070 to beat dotenv, got %d", cfg.Port)
	}
	if !cfg.Debug {
		t.Fatalf("expected Debug=true")
	}
	if cfg.Timeout != 15*time.Second {
		t.Fatalf("expected default Timeout=15s, got %v", cfg.Timeout)
	}
}

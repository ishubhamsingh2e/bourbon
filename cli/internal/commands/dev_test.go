package commands

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"testing"
	"time"
)

func TestDevDryRun(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "bourbon_dev_test_*")
	if err != nil {
		t.Fatalf("failed creating temp dir: %v", err)
	}
	defer func() { _ = os.RemoveAll(tempDir) }()

	oldWd, _ := os.Getwd()
	_ = os.Chdir(tempDir)
	defer func() { _ = os.Chdir(oldWd) }()

	manifest := `version: "1"
project:
  name: "dev-app"
  profile: "fullstack"
  structure: "feature"
  go_module: "dev-app"

paths:
  source_dir: "apps"
  migrations_dir: "db/migrations"
`
	_ = os.WriteFile("bourbon.yaml", []byte(manifest), 0644)

	var stdout, stderr bytes.Buffer
	runner := NewRunner(&stdout, &stderr)

	code := runner.Run([]string{"dev", "--dry-run"})
	if code != 0 {
		t.Errorf("dev --dry-run failed with code %d, stderr: %s", code, stderr.String())
	}
}

func TestClassifyDevChange(t *testing.T) {
	cases := []struct {
		path             string
		rebuildTemplates bool
		want             devAction
	}{
		{"internal/handlers/orders.go", false, devActionRebuild},
		{"go.mod", false, devActionRebuild},
		{"go.work", false, devActionRebuild},
		{".env", false, devActionRestart},
		{".env.development", false, devActionRestart},
		{"internal/handlers/orders_test.go", false, devActionIgnore},
		{"bourbon.yaml", false, devActionIgnore},
		{"db/migrations/001_init.sql", false, devActionIgnore},
		{"README.md", false, devActionIgnore},
		{"templates/index.html", false, devActionIgnore},
		{"templates/index.html", true, devActionRebuild},
		{"templates/mail.tmpl", true, devActionRebuild},
	}

	for _, tc := range cases {
		if got := classifyDevChange(tc.path, tc.rebuildTemplates); got != tc.want {
			t.Errorf("classifyDevChange(%q, %v) = %v, want %v", tc.path, tc.rebuildTemplates, got, tc.want)
		}
	}
}

func TestDevProxyBlueGreenSwap(t *testing.T) {
	v1 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("v1"))
	}))
	defer v1.Close()

	v2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("v2"))
	}))
	defer v2.Close()

	u1, _ := url.Parse(v1.URL)
	u2, _ := url.Parse(v2.URL)

	proxy := newDevProxy()
	proxy.SetTarget(u1)

	front := httptest.NewServer(proxy)
	defer front.Close()

	resp, err := http.Get(front.URL + "/ping")
	if err != nil {
		t.Fatalf("GET v1 failed: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if string(body) != "v1" {
		t.Fatalf("expected v1, got %q", string(body))
	}

	proxy.SetSwapping(true)
	go func() {
		time.Sleep(80 * time.Millisecond)
		proxy.SetTarget(u2)
	}()

	resp2, err := http.Get(front.URL + "/ping")
	if err != nil {
		t.Fatalf("GET during swap failed: %v", err)
	}
	body2, _ := io.ReadAll(resp2.Body)
	_ = resp2.Body.Close()
	if resp2.StatusCode != http.StatusOK || string(body2) != "v2" {
		t.Fatalf("expected 200 v2 after swap, got %d %q", resp2.StatusCode, string(body2))
	}
}

package commands

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunNewCommandWithDefaults(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "bourbon_cli_test_*")
	if err != nil {
		t.Fatalf("failed creating temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	configDir := filepath.Join(tempDir, "bourbon_config")
	os.Setenv("BOURBON_CONFIG_DIR", configDir)
	defer os.Unsetenv("BOURBON_CONFIG_DIR")

	oldWd, _ := os.Getwd()
	_ = os.Chdir(tempDir)
	defer os.Chdir(oldWd)

	var stdout, stderr bytes.Buffer
	runner := NewRunner(&stdout, &stderr)

	code := runner.Run([]string{
		"new", "demo-app",
		"--defaults",
		"--profile=api",
		"--structure=feature",
		"--db=sqlite",
		"--cache=memory",
		"--auth=jwt",
	})
	if code != 0 {
		t.Fatalf("runNew failed with code %d, stderr: %s", code, stderr.String())
	}

	// Verify generated modular config files
	expectedFiles := []string{
		"demo-app/.env",
		"demo-app/.env.example",
		"demo-app/bourbon.yaml",
		"demo-app/go.mod",
		"demo-app/config/settings.go",
		"demo-app/internal/platform/container.go",
		"demo-app/internal/modules/system/routes.go",
		"demo-app/internal/modules/users/controller.go",
		"demo-app/internal/modules/users/service.go",
		"demo-app/internal/modules/users/repository.go",
		"demo-app/internal/modules/users/model.go",
		"demo-app/internal/modules/users/routes.go",
		"demo-app/main.go",
		"demo-app/main_test.go",
	}

	for _, file := range expectedFiles {
		if _, err := os.Stat(file); err != nil {
			t.Errorf("expected file missing: %s (%v)", file, err)
		}
	}

	goModBytes, err := os.ReadFile("demo-app/go.mod")
	if err != nil {
		t.Fatalf("failed reading generated go.mod: %v", err)
	}
	goMod := string(goModBytes)
	if strings.Contains(goMod, "replace ") {
		t.Errorf("generated go.mod must not contain local replace directive by default, got:\n%s", goMod)
	}
	if !strings.Contains(goMod, "github.com/ishubhamsingh2e/bourbon/framework v"+Version) {
		t.Errorf("generated go.mod missing expected bourbon framework requirement v%s, got:\n%s", Version, goMod)
	}
}

func TestRunNewCommandLayeredStructure(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "bourbon_layered_test_*")
	if err != nil {
		t.Fatalf("failed creating temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	configDir := filepath.Join(tempDir, "bourbon_config")
	os.Setenv("BOURBON_CONFIG_DIR", configDir)
	defer os.Unsetenv("BOURBON_CONFIG_DIR")

	oldWd, _ := os.Getwd()
	_ = os.Chdir(tempDir)
	defer os.Chdir(oldWd)

	var stdout, stderr bytes.Buffer
	runner := NewRunner(&stdout, &stderr)

	code := runner.Run([]string{
		"new", "layered-app",
		"--defaults",
		"--profile=fullstack",
		"--structure=layered",
		"--no-remember",
	})
	if code != 0 {
		t.Fatalf("runNew layered failed with code %d, stderr: %s", code, stderr.String())
	}

	if _, err := os.Stat("layered-app/controllers/users_controller.go"); err != nil {
		t.Errorf("expected layered-app/controllers/users_controller.go to exist: %v", err)
	}
	if _, err := os.Stat("layered-app/config/settings.go"); err != nil {
		t.Errorf("expected layered-app/config/settings.go to exist: %v", err)
	}
	if _, err := os.Stat("layered-app/main.go"); err != nil {
		t.Errorf("expected layered-app/main.go to exist: %v", err)
	}
}

func TestRunNewAndInitWithWorkspaceFlag(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "bourbon_ws_test_*")
	if err != nil {
		t.Fatalf("failed creating temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	configDir := filepath.Join(tempDir, "bourbon_config")
	t.Setenv("BOURBON_CONFIG_DIR", configDir)

	oldWd, _ := os.Getwd()
	_ = os.Chdir(tempDir)
	defer os.Chdir(oldWd)

	var stdout, stderr bytes.Buffer
	runner := NewRunner(&stdout, &stderr)

	code := runner.Run([]string{
		"new", "ws-app",
		"--defaults",
		"--workspace",
		"--no-remember",
	})
	if code != 0 {
		t.Fatalf("new --workspace failed (%d): %s", code, stderr.String())
	}

	wsBytes, err := os.ReadFile("ws-app/go.work")
	if err != nil {
		t.Fatalf("expected ws-app/go.work: %v", err)
	}
	if !strings.Contains(string(wsBytes), "go 1.26.0") || !strings.Contains(string(wsBytes), "\t.\n") {
		t.Fatalf("unexpected go.work content:\n%s", string(wsBytes))
	}

	initDir := filepath.Join(tempDir, "existing-repo")
	if err := os.MkdirAll(initDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(initDir, "go.mod"), []byte("module example.com/existing\n\ngo 1.26.0\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(initDir); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	stderr.Reset()
	if code := runner.Run([]string{"init", "--workspace"}); code != 0 {
		t.Fatalf("init --workspace failed (%d): %s", code, stderr.String())
	}
	if _, err := os.Stat(filepath.Join(initDir, "go.work")); err != nil {
		t.Fatalf("expected existing-repo/go.work: %v", err)
	}
}

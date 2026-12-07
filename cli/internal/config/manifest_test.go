package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestManifestRoundtrip(t *testing.T) {
	manifest := DefaultManifest("shop-api", "github.com/example/shop-api", "api", "feature")
	manifest.Project.Entrypoint = "./cmd/api"
	manifest.Project.MigrateCmd = "./cmd/migrate"
	manifest.Paths.Overrides["controller"] = "internal/http/{name}_handler.go"

	yamlStr := manifest.FormatYAML()

	parsed, err := ParseSimpleYAML([]byte(yamlStr))
	if err != nil {
		t.Fatalf("failed parsing generated YAML: %v", err)
	}

	if parsed.Project.Name != "shop-api" {
		t.Errorf("expected name 'shop-api', got: %s", parsed.Project.Name)
	}
	if parsed.Project.Entrypoint != "./cmd/api" {
		t.Errorf("expected entrypoint './cmd/api', got: %s", parsed.Project.Entrypoint)
	}
	if parsed.Project.MigrateCmd != "./cmd/migrate" {
		t.Errorf("expected migrate_cmd './cmd/migrate', got: %s", parsed.Project.MigrateCmd)
	}
	if parsed.Paths.Overrides["controller"] != "internal/http/{name}_handler.go" {
		t.Errorf("expected controller override preserved, got: %v", parsed.Paths.Overrides)
	}
}

func TestFindProjectRootGoModFallback(t *testing.T) {
	root := t.TempDir()
	_ = os.WriteFile(filepath.Join(root, "go.mod"), []byte("module github.com/acme/custom\n\ngo 1.25\n"), 0644)
	_ = os.MkdirAll(filepath.Join(root, "cmd", "api"), 0755)
	_ = os.WriteFile(filepath.Join(root, "cmd", "api", "main.go"), []byte("package main\nfunc main() {}\n"), 0644)
	_ = os.MkdirAll(filepath.Join(root, "sql", "migrations"), 0755)
	_ = os.MkdirAll(filepath.Join(root, "internal", "domain"), 0755)

	foundDir, manifest, err := FindProjectRoot(filepath.Join(root, "internal", "domain"))
	if err != nil {
		t.Fatalf("FindProjectRoot failed: %v", err)
	}
	if foundDir != root {
		t.Fatalf("expected root %q, got %q", root, foundDir)
	}
	if manifest.Project.GoModule != "github.com/acme/custom" {
		t.Fatalf("expected module parsed from go.mod, got %q", manifest.Project.GoModule)
	}
	if manifest.Project.Entrypoint != "./cmd/api" {
		t.Fatalf("expected detected entrypoint './cmd/api', got %q", manifest.Project.Entrypoint)
	}
	if manifest.Project.Structure != "hexagonal" {
		t.Fatalf("expected detected hexagonal structure, got %q", manifest.Project.Structure)
	}
	if manifest.Paths.MigrationsDir != "sql/migrations" {
		t.Fatalf("expected detected sql/migrations, got %q", manifest.Paths.MigrationsDir)
	}
}

package commands

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ishubhamsingh2e/bourbon/cli/internal/config"
)

func repoRootForTest(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Clean(filepath.Join(wd, "..", "..", ".."))
}

func TestCustomMigrationsAndBuildDryRun(t *testing.T) {
	bourbonRoot := repoRootForTest(t)
	root := t.TempDir()
	_ = os.WriteFile(filepath.Join(root, "go.mod"), []byte("module example.com/customapp\n\ngo 1.26.0\n\nrequire (\n\tgithub.com/ishubhamsingh2e/bourbon/framework v0.0.1\n\tgithub.com/ishubhamsingh2e/bourbon/adapters/sqlite v0.0.1\n)\n\nreplace github.com/ishubhamsingh2e/bourbon/framework => "+filepath.Join(bourbonRoot, "framework")+"\nreplace github.com/ishubhamsingh2e/bourbon/adapters/sqlite => "+filepath.Join(bourbonRoot, "adapters", "sqlite")+"\n"), 0644)
	seedLocalGoSum(root, filepath.Join(bourbonRoot, "framework", "go.sum"))
	seedLocalGoSum(root, filepath.Join(bourbonRoot, "adapters", "sqlite", "go.sum"))
	seedLocalGoModIndirects(root, filepath.Join(bourbonRoot, "framework", "go.mod"), filepath.Join(bourbonRoot, "adapters", "sqlite", "go.mod"))
	_ = os.MkdirAll(filepath.Join(root, "cmd", "api"), 0755)
	_ = os.WriteFile(filepath.Join(root, "cmd", "api", "main.go"), []byte("package main\nfunc main() {}\n"), 0644)
	_ = os.MkdirAll(filepath.Join(root, "internal", "domain"), 0755)
	_ = os.MkdirAll(filepath.Join(root, "sql", "migrations"), 0755)
	_ = os.WriteFile(filepath.Join(root, "bourbon.yaml"), []byte("version: \"1\"\n\nproject:\n  name: customapp\n  profile: api\n  structure: hexagonal\n  go_module: example.com/customapp\n  entrypoint: \"./cmd/api\"\n\npaths:\n  source_dir: \"internal/adapters/http\"\n  migrations_dir: \"sql/migrations\"\n"), 0644)

	oldWd, _ := os.Getwd()
	_ = os.Chdir(filepath.Join(root, "internal", "domain"))
	defer func() { _ = os.Chdir(oldWd) }()

	var stdout, stderr bytes.Buffer
	runner := NewRunner(&stdout, &stderr)

	stdout.Reset()
	stderr.Reset()
	if code := runner.Run([]string{"db", "makemigrations", "add_orders"}); code != 0 {
		t.Fatalf("db makemigrations failed: %s", stderr.String())
	}
	files, _ := filepath.Glob(filepath.Join(root, "sql", "migrations", "*_add_orders.go"))
	if len(files) != 1 {
		t.Fatalf("expected 1 Go migration in sql/migrations, got %v", files)
	}

	stdout.Reset()
	if code := runner.Run([]string{"db", "dryrun"}); code != 0 {
		t.Fatalf("db dryrun failed: %s %s", stdout.String(), stderr.String())
	}

	// Verify ephemeral Go migration runner via DATABASE_URL when cmd/migrate does not exist
	dbPath := filepath.Join(root, "direct_test.db")
	t.Setenv("DATABASE_URL", "sqlite://"+dbPath)

	stdout.Reset()
	stderr.Reset()
	if code := runner.Run([]string{"db", "migrate"}); code != 0 {
		t.Fatalf("direct db migrate failed: %s %s", stdout.String(), stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	if code := runner.Run([]string{"db", "status"}); code != 0 || !strings.Contains(stdout.String(), "Applied") {
		t.Fatalf("direct db status failed: code=%d out=%s err=%s", code, stdout.String(), stderr.String())
	}

	stdout.Reset()
	if code := runner.Run([]string{"build", "--dry-run"}); code != 0 || !strings.Contains(stdout.String(), "./cmd/api") {
		t.Fatalf("build --dry-run failed or ignored entrypoint: code=%d out=%s err=%s", code, stdout.String(), stderr.String())
	}

	stdout.Reset()
	if code := runner.Run([]string{"dev", "--dry-run"}); code != 0 || !strings.Contains(stdout.String(), "./cmd/api") {
		t.Fatalf("dev --dry-run failed or ignored entrypoint: code=%d out=%s err=%s", code, stdout.String(), stderr.String())
	}
}

func TestGeneratedComponentsCompileAcrossAllStructures(t *testing.T) {
	bourbonRoot := repoRootForTest(t)

	for _, structure := range []string{"feature", "layered", "hexagonal", "minimal"} {
		t.Run(structure, func(t *testing.T) {
			projDir := t.TempDir()
			modContent := "module example.com/testproj\n\ngo 1.26.0\n\nrequire github.com/ishubhamsingh2e/bourbon/framework v0.0.1\n\nreplace github.com/ishubhamsingh2e/bourbon/framework => " + filepath.Join(bourbonRoot, "framework") + "\n"
			_ = os.WriteFile(filepath.Join(projDir, "go.mod"), []byte(modContent), 0644)
			seedLocalGoSum(projDir, filepath.Join(bourbonRoot, "framework", "go.sum"))
			seedLocalGoModIndirects(projDir, filepath.Join(bourbonRoot, "framework", "go.mod"))

			oldWd, _ := os.Getwd()
			_ = os.Chdir(projDir)
			defer func() { _ = os.Chdir(oldWd) }()

			var stdout, stderr bytes.Buffer
			runner := NewRunner(&stdout, &stderr)

			m := config.DefaultManifest("testproj", "example.com/testproj", "api", structure)
			if err := os.WriteFile(filepath.Join(projDir, "bourbon.yaml"), []byte(m.FormatYAML()), 0644); err != nil {
				t.Fatalf("write bourbon.yaml (%s) failed: %v", structure, err)
			}

			stdout.Reset()
			stderr.Reset()
			if code := runner.Run([]string{"make", "app", "order"}); code != 0 {
				t.Fatalf("make app order (%s) failed: %s", structure, stderr.String())
			}

			// Verify .bourbon/templates override support on middleware
			overrideDir := filepath.Join(projDir, ".bourbon", "templates")
			_ = os.MkdirAll(overrideDir, 0755)
			_ = os.WriteFile(filepath.Join(overrideDir, "middleware.go.tmpl"), []byte("package {{.Package}}\n\n// custom-override\nfunc {{.Pascal}}() {}\n"), 0644)

			stdout.Reset()
			stderr.Reset()
			if code := runner.Run([]string{"make", "middleware", "trace_tag"}); code != 0 {
				t.Fatalf("make middleware (%s) failed: %s", structure, stderr.String())
			}

			cmdTest := exec.Command("go", "test", "./...")
			cmdTest.Dir = projDir
			if out, err := cmdTest.CombinedOutput(); err != nil {
				t.Fatalf("generated %s project failed `go test ./...`: %v\n%s", structure, err, string(out))
			}
		})
	}
}

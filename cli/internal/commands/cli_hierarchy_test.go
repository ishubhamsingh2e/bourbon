package commands

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestUniformGroupHelpAndCompletions(t *testing.T) {
	tempDir := t.TempDir()
	oldWd, _ := os.Getwd()
	_ = os.Chdir(tempDir)
	defer func() { _ = os.Chdir(oldWd) }()

	_ = os.WriteFile("go.mod", []byte("module compapp\n\ngo 1.26.0\n"), 0644)
	_ = os.MkdirAll(filepath.Join("internal", "modules", "orders"), 0755)
	_ = os.MkdirAll(filepath.Join("internal", "modules", "payments"), 0755)

	cases := []struct {
		args     []string
		contains string
	}{
		{[]string{"db"}, "makemigrations"},
		{[]string{"project"}, "new"},
		{[]string{"app"}, "dev"},
		{[]string{"make"}, "controller"},
		{[]string{"system"}, "completion"},
		{[]string{"help", "db", "makemigrations"}, "Create a timestamped Go migration file"},
		{[]string{"system", "completion", "zsh"}, "#compdef bourbon"},
		{[]string{"completion", "bash"}, "__start_bourbon"},
		{[]string{"__complete", "new", "--structure="}, "hexagonal"},
		{[]string{"__complete", "make", "controller", "ord"}, "orders"},
		{[]string{"project", "info"}, "compapp"},
	}

	for _, tc := range cases {
		var stdout, stderr bytes.Buffer
		runner := NewRunner(&stdout, &stderr)
		code := runner.Run(tc.args)
		if code != 0 {
			t.Fatalf("args %v failed with code %d: stdout=%s stderr=%s", tc.args, code, stdout.String(), stderr.String())
		}
		combined := stdout.String() + stderr.String()
		if !strings.Contains(combined, tc.contains) {
			t.Fatalf("args %v output missing %q:\n%s", tc.args, tc.contains, combined)
		}
	}
}

func TestDBHierarchyLifecycle(t *testing.T) {
	bourbonRoot := repoRootForTest(t)
	tempDir := t.TempDir()
	oldWd, _ := os.Getwd()
	_ = os.Chdir(tempDir)
	defer func() { _ = os.Chdir(oldWd) }()

	_ = os.WriteFile("go.mod", []byte("module dbapp\n\ngo 1.26.0\n\nrequire (\n\tgithub.com/ishubhamsingh2e/bourbon/framework v0.0.1\n\tgithub.com/ishubhamsingh2e/bourbon/adapters/sqlite v0.0.1\n)\n\nreplace github.com/ishubhamsingh2e/bourbon/framework => "+filepath.Join(bourbonRoot, "framework")+"\nreplace github.com/ishubhamsingh2e/bourbon/adapters/sqlite => "+filepath.Join(bourbonRoot, "adapters", "sqlite")+"\n"), 0644)
	seedLocalGoSum(tempDir, filepath.Join(bourbonRoot, "framework", "go.sum"))
	seedLocalGoSum(tempDir, filepath.Join(bourbonRoot, "adapters", "sqlite", "go.sum"))
	seedLocalGoModIndirects(tempDir, filepath.Join(bourbonRoot, "framework", "go.mod"), filepath.Join(bourbonRoot, "adapters", "sqlite", "go.mod"))
	dbFile := filepath.Join(tempDir, "test.db")
	t.Setenv("DATABASE_URL", "sqlite://"+dbFile)

	// Test interactive db makemigrations when name is omitted
	var stdout, stderr bytes.Buffer
	runner := NewRunnerWithInput(strings.NewReader("create_widgets\n"), &stdout, &stderr)
	if code := runner.Run([]string{"db", "makemigrations"}); code != 0 {
		t.Fatalf("interactive db makemigrations failed: %s", stderr.String())
	}
	files, _ := filepath.Glob(filepath.Join(tempDir, "db", "migrations", "*_create_widgets.go"))
	if len(files) != 1 {
		t.Fatalf("expected 1 widget Go migration, got %v", files)
	}

	for _, args := range [][]string{
		{"db", "dryrun"},
		{"db", "migrate"},
		{"db", "status"},
		{"db", "reset", "--yes"},
	} {
		stdout.Reset()
		stderr.Reset()
		r := NewRunner(&stdout, &stderr)
		if code := r.Run(args); code != 0 {
			t.Fatalf("command %v failed: stdout=%s stderr=%s", args, stdout.String(), stderr.String())
		}
	}
}

func TestInteractiveNewWizardGeneratesRunnableProject(t *testing.T) {
	bourbonRoot := repoRootForTest(t)
	tempDir := t.TempDir()
	oldWd, _ := os.Getwd()
	_ = os.Chdir(tempDir)
	defer func() { _ = os.Chdir(oldWd) }()

	configDir := filepath.Join(tempDir, "bourbon_cfg")
	t.Setenv("BOURBON_CONFIG_DIR", configDir)
	t.Setenv("BOURBON_ROOT", bourbonRoot)

	// Simulate user answering interactive prompts for bare `bourbon project new`
	wizardInput := strings.Join([]string{
		"wizard-app",
		"example.com/wizard",
		"api",
		"feature",
		"sqlite",
		"memory",
		"jwt",
	}, "\n") + "\n"

	var stdout, stderr bytes.Buffer
	runner := NewRunnerWithInput(strings.NewReader(wizardInput), &stdout, &stderr)
	if code := runner.Run([]string{"project", "new", "--no-remember"}); code != 0 {
		t.Fatalf("interactive project new failed: stdout=%s stderr=%s", stdout.String(), stderr.String())
	}

	out := stdout.String()
	for _, prompt := range []string{"Project name", "Go module path", "Profile", "Structure", "Database", "Cache", "Auth"} {
		if !strings.Contains(out, prompt) {
			t.Fatalf("expected wizard prompt %q in output:\n%s", prompt, out)
		}
	}

	appDir := filepath.Join(tempDir, "wizard-app")
	settingsBytes, err := os.ReadFile(filepath.Join(appDir, "config", "settings.go"))
	if err != nil {
		t.Fatalf("missing generated settings.go: %v", err)
	}
	if !strings.Contains(string(settingsBytes), "config.LoadEnv") {
		t.Fatalf("expected generated settings.go to use config.LoadEnv:\n%s", string(settingsBytes))
	}

	// Interactive make app with omitted name
	stdout.Reset()
	stderr.Reset()
	_ = os.Chdir(appDir)
	makeRunner := NewRunnerWithInput(strings.NewReader("invoice\n"), &stdout, &stderr)
	if code := makeRunner.Run([]string{"make", "app"}); code != 0 {
		t.Fatalf("interactive make app failed: %s", stderr.String())
	}

	// Run go test ./... in generated starter project to prove abstractions + code compile and pass.
	// If offline/read-only GOMODCACHE prevented `go mod tidy` from writing go.sum and indirect deps,
	// reuse the repo's verified SQLite app go.sum and indirect block for local compilation verification.
	if _, statErr := os.Stat(filepath.Join(appDir, "go.sum")); os.IsNotExist(statErr) {
		if sumData, readErr := os.ReadFile(filepath.Join(bourbonRoot, "examples", "todo", "go.sum")); readErr == nil {
			_ = os.WriteFile(filepath.Join(appDir, "go.sum"), sumData, 0644)
		}
		if todoMod, readErr := os.ReadFile(filepath.Join(bourbonRoot, "examples", "todo", "go.mod")); readErr == nil {
			var indirectLines []string
			for _, line := range strings.Split(string(todoMod), "\n") {
				if strings.Contains(line, "// indirect") {
					indirectLines = append(indirectLines, line)
				}
			}
			if len(indirectLines) > 0 {
				if curMod, err := os.ReadFile(filepath.Join(appDir, "go.mod")); err == nil {
					updated := string(curMod) + "\nrequire (\n" + strings.Join(indirectLines, "\n") + "\n)\n"
					_ = os.WriteFile(filepath.Join(appDir, "go.mod"), []byte(updated), 0644)
				}
			}
		}
	}
	cmdTest := exec.Command("go", "test", "./...")
	cmdTest.Dir = appDir
	if testOut, err := cmdTest.CombinedOutput(); err != nil {
		t.Fatalf("generated starter app failed `go test ./...`: %v\n%s", err, string(testOut))
	}
}

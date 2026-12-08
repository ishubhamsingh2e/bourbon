package commands

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/ishubhamsingh2e/bourbon/cli/internal/config"
	"github.com/spf13/cobra"
)

func newMigrateCmd() *cobra.Command {
	migrateCmd := &cobra.Command{
		Use:        "migrate [command]",
		Short:      "Manage database migrations (deprecated: use 'bourbon db')",
		Hidden:     true,
		Deprecated: "use 'bourbon db <makemigrations|migrate|rollback|status|dryrun>' instead",
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runProjectMigrate(cmd, "up")
		},
	}

	migrateCmd.AddCommand(
		newDBMigrateCmd(),
		newDBRollbackCmd(),
		newDBStatusCmd(),
		newDBDryRunCmd(),
		newDBMakeMigrationsCmd(),
	)

	return migrateCmd
}

func resolveMigrationsDir(dirOverride string) (string, string, *config.Manifest) {
	rootDir, manifest, err := config.FindProjectRoot(".")
	if err != nil || rootDir == "" {
		rootDir = "."
	}

	migRel := dirOverride
	if migRel == "" && manifest != nil && manifest.Paths.MigrationsDir != "" {
		migRel = manifest.Paths.MigrationsDir
	}
	if migRel == "" {
		migRel = filepath.Join("db", "migrations")
	}

	return rootDir, filepath.Join(rootDir, filepath.FromSlash(migRel)), manifest
}

func runProjectMigrate(cmd *cobra.Command, action string) error {
	return runProjectMigrateWithDir(cmd, action, "")
}

func runProjectMigrateWithDir(cmd *cobra.Command, action, dirOverride string) error {
	if action == "reset" && strings.EqualFold(os.Getenv("APP_ENV"), "production") {
		return fmt.Errorf("migrate reset is blocked when APP_ENV=production")
	}

	rootDir, migDir, manifest := resolveMigrationsDir(dirOverride)
	migTarget := filepath.Join("cmd", "migrate")
	if manifest != nil && manifest.Project.MigrateCmd != "" {
		migTarget = filepath.FromSlash(strings.TrimPrefix(manifest.Project.MigrateCmd, "./"))
	}

	runnerPath := filepath.Join(rootDir, migTarget, "main.go")
	if _, err := os.Stat(runnerPath); err == nil {
		runArg := "./" + filepath.ToSlash(migTarget)
		c := exec.Command("go", "run", runArg, action)
		c.Dir = rootDir
		c.Stdout = cmd.OutOrStdout()
		c.Stderr = cmd.OutOrStderr()
		c.Stdin = cmd.InOrStdin()

		if err := c.Run(); err != nil {
			return fmt.Errorf("migration runner failed: %w", err)
		}
		return nil
	}

	if hasGoMigrations(migDir) && manifest != nil && manifest.Project.GoModule != "" {
		return runEphemeralGoMigrations(cmd, rootDir, migDir, manifest, action)
	}

	return fmt.Errorf("no migration runner found at %s. Ensure cmd/migrate/main.go or Go migrations exist in your project", filepath.Join(migTarget, "main.go"))
}

func hasGoMigrations(migDir string) bool {
	files, err := filepath.Glob(filepath.Join(migDir, "*.go"))
	return err == nil && len(files) > 0
}

func runEphemeralGoMigrations(cmd *cobra.Command, rootDir, migDir string, manifest *config.Manifest, action string) error {
	relMig, err := filepath.Rel(rootDir, migDir)
	if err != nil {
		return err
	}
	migImport := manifest.Project.GoModule + "/" + filepath.ToSlash(relMig)

	dsn := lookupSetting(rootDir, "DATABASE_URL")
	if dsn == "" && action != "dryrun" && action != "plan" {
		return fmt.Errorf("DATABASE_URL is required to execute Go migrations without cmd/migrate/main.go")
	}

	tmpRel := ".bourbon_mig_tmp"
	tmpDir := filepath.Join(rootDir, tmpRel)
	if err := os.MkdirAll(tmpDir, 0755); err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	driverImport := ""
	if dsn != "" {
		lower := strings.ToLower(dsn)
		switch {
		case strings.HasPrefix(lower, "postgres://"), strings.HasPrefix(lower, "postgresql://"):
			driverImport = "\t_ \"github.com/ishubhamsingh2e/bourbon/adapters/postgres\"\n"
		case strings.HasPrefix(lower, "mysql://"), strings.Contains(lower, "@tcp("):
			driverImport = "\t_ \"github.com/ishubhamsingh2e/bourbon/adapters/mysql\"\n"
		default:
			driverImport = "\t_ \"github.com/ishubhamsingh2e/bourbon/adapters/sqlite\"\n"
		}
	}

	runnerSrc := fmt.Sprintf(`package main

import (
	"context"
	"log"
	"os"

	_ %q
%s	"github.com/ishubhamsingh2e/bourbon/framework/database"
	"github.com/ishubhamsingh2e/bourbon/framework/database/migrator"
)

func main() {
	var db database.DB
	if dsn := os.Getenv("BOURBON_MIGRATE_DSN"); dsn != "" {
		opened, err := database.OpenURL(dsn)
		if err != nil {
			log.Fatal(err)
		}
		defer func() { _ = opened.Close() }()
		db = opened
	}
	if err := migrator.RunGoCLI(context.Background(), db, nil, os.Stdout, os.Args[1:]...); err != nil {
		log.Fatal(err)
	}
}
`, migImport, driverImport)

	if err := os.WriteFile(filepath.Join(tmpDir, "main.go"), []byte(runnerSrc), 0644); err != nil {
		return err
	}

	runArgs := []string{"run"}
	if _, sumErr := os.Stat(filepath.Join(rootDir, "go.sum")); os.IsNotExist(sumErr) {
		runArgs = append(runArgs, "-mod=mod")
	}
	runArgs = append(runArgs, "./"+tmpRel, action)
	c := exec.Command("go", runArgs...)
	c.Dir = rootDir
	c.Env = append(os.Environ(), "BOURBON_MIGRATE_DSN="+dsn)
	c.Stdout = cmd.OutOrStdout()
	c.Stderr = cmd.OutOrStderr()
	c.Stdin = cmd.InOrStdin()
	if err := c.Run(); err != nil {
		return fmt.Errorf("go migration runner failed: %w", err)
	}
	return nil
}

func lookupSetting(rootDir, key string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	data, err := os.ReadFile(filepath.Join(rootDir, ".env"))
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(data), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		parts := strings.SplitN(trimmed, "=", 2)
		if len(parts) == 2 && strings.TrimSpace(parts[0]) == key {
			return strings.Trim(strings.TrimSpace(parts[1]), `"'`)
		}
	}
	return ""
}

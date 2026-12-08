package commands

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/ishubhamsingh2e/bourbon/framework/database/migrator"
	"github.com/spf13/cobra"
)

func newDBCmd() *cobra.Command {
	dbCmd := &cobra.Command{
		Use:   "db",
		Short: "Database migrations, inspection, and schema lifecycle management",
		Long:  "Manage database schema migrations consistently across SQLite, PostgreSQL, and MySQL projects using either ./cmd/migrate or direct DATABASE_URL execution.",
	}
	configureGroup(dbCmd, "workflows", `  bourbon db makemigrations create_orders_table
  bourbon db dryrun
  bourbon db migrate
  bourbon db status
  bourbon db rollback`)

	dbCmd.AddCommand(
		newDBMakeMigrationsCmd(),
		newDBMigrateCmd(),
		newDBRollbackCmd(),
		newDBStatusCmd(),
		newDBDryRunCmd(),
		newDBResetCmd(),
	)

	return dbCmd
}

func newDBMakeMigrationsCmd() *cobra.Command {
	var dirOverride string
	var interactive bool

	c := &cobra.Command{
		Use:     "makemigrations [name]",
		Aliases: []string{"create"},
		Short:   "Generate a new timestamped Go schema.Blueprint migration file",
		Long:    "Create a timestamped Go migration file containing Up and Down schema.Blueprint handlers inside your configured migrations directory.",
		Example: `  bourbon db makemigrations create_orders_table
  bourbon db makemigrations -i
  bourbon db makemigrations add_index --dir internal/db/migrations`,
		Args:              cobra.MaximumNArgs(1),
		ValidArgsFunction: completeMigrationNames,
		RunE: func(cmd *cobra.Command, args []string) error {
			name, err := resolveNameOrPrompt(cmd, args, interactive, "Migration name", "create_orders_table")
			if err != nil {
				return err
			}
			return runCreateMigration(cmd, name, dirOverride)
		},
	}
	c.Flags().StringVar(&dirOverride, "dir", "", "Override migrations directory")
	c.Flags().BoolVarP(&interactive, "interactive", "i", false, "Prompt interactively for migration name")
	return c
}

func newDBMigrateCmd() *cobra.Command {
	return &cobra.Command{
		Use:     "migrate",
		Aliases: []string{"up"},
		Short:   "Apply all pending database migrations",
		Example: `  bourbon db migrate`,
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runProjectMigrate(cmd, "up")
		},
	}
}

func newDBRollbackCmd() *cobra.Command {
	return &cobra.Command{
		Use:     "rollback",
		Aliases: []string{"down"},
		Short:   "Rollback the last applied database migration",
		Example: `  bourbon db rollback`,
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runProjectMigrate(cmd, "rollback")
		},
	}
}

func newDBStatusCmd() *cobra.Command {
	return &cobra.Command{
		Use:     "status",
		Short:   "Display applied and pending database migrations",
		Example: `  bourbon db status`,
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runProjectMigrate(cmd, "status")
		},
	}
}

func newDBDryRunCmd() *cobra.Command {
	var dirOverride string

	c := &cobra.Command{
		Use:     "dryrun",
		Aliases: []string{"plan"},
		Short:   "Audit migration SQL files and flag destructive operations without executing",
		Example: `  bourbon db dryrun
  bourbon db dryrun --dir sql/migrations`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runDryRunMigrations(cmd, dirOverride)
		},
	}
	c.Flags().StringVar(&dirOverride, "dir", "", "Override migrations directory")
	return c
}

func newDBResetCmd() *cobra.Command {
	var yes bool

	c := &cobra.Command{
		Use:     "reset",
		Short:   "Rollback all applied database migrations (blocked when APP_ENV=production)",
		Example: `  bourbon db reset --yes`,
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if strings.EqualFold(os.Getenv("APP_ENV"), "production") {
				return fmt.Errorf("db reset is blocked when APP_ENV=production")
			}
			if !yes && isInteractiveInput(cmd, false) {
				if !promptConfirm(bufio.NewReader(cmd.InOrStdin()), cmd.OutOrStdout(), "Rollback ALL applied migrations?", false) {
					cmd.Println("Aborted.")
					return nil
				}
			}
			return runProjectMigrate(cmd, "reset")
		},
	}
	c.Flags().BoolVarP(&yes, "yes", "y", false, "Confirm resetting all migrations without prompting")
	return c
}

func runCreateMigration(cmd *cobra.Command, name, dirOverride string) error {
	rootDir, migDir, _ := resolveMigrationsDir(dirOverride)
	dest, err := migrator.CreateGo(migDir, name)
	if err != nil {
		return fmt.Errorf("failed creating migration file: %w", err)
	}

	relDest, err := filepath.Rel(rootDir, dest)
	if err != nil {
		relDest = dest
	}
	cmd.Printf("Created migration: %s\n", relDest)
	return nil
}

func runDryRunMigrations(cmd *cobra.Command, dirOverride string) error {
	return runProjectMigrateWithDir(cmd, "dryrun", dirOverride)
}

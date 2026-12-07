package commands

import (
	"fmt"
	"path/filepath"

	"github.com/ishubhamsingh2e/bourbon/cli/internal/config"
	"github.com/ishubhamsingh2e/bourbon/cli/internal/generator"
	"github.com/ishubhamsingh2e/bourbon/cli/internal/layout"
	"github.com/ishubhamsingh2e/bourbon/cli/internal/templates"
	"github.com/ishubhamsingh2e/bourbon/framework/database/migrator"
	"github.com/spf13/cobra"
)

type makeOptions struct {
	force       bool
	to          string
	pkg         string
	interactive bool
}

func newMakeCmd() *cobra.Command {
	opts := &makeOptions{}

	makeCmd := &cobra.Command{
		Use:   "make",
		Short: "Generate boilerplate components, modules, middleware, jobs, and tests",
		Long:  "Scaffold Go components adhering to your project's bourbon.yaml layout (feature, layered, hexagonal, minimal, or custom path overrides).",
	}
	configureGroup(makeCmd, "workflows", `  bourbon make app orders
  bourbon make controller -i
  bourbon make service billing --to internal/billing
  bourbon make middleware rate_guard`)

	makeCmd.PersistentFlags().BoolVarP(&opts.force, "force", "f", false, "Overwrite existing files")
	makeCmd.PersistentFlags().StringVar(&opts.to, "to", "", "Override target directory or .go file path")
	makeCmd.PersistentFlags().StringVar(&opts.pkg, "pkg", "", "Override generated Go package name")
	makeCmd.PersistentFlags().BoolVarP(&opts.interactive, "interactive", "i", false, "Prompt interactively when component name is omitted")

	makeCmd.AddCommand(
		newMakeAppCmd(opts),
		newMakeSingleCmd("controller", "Generate a new HTTP controller", "controller.go.tmpl", opts),
		newMakeSingleCmd("service", "Generate a new service layer component", "service.go.tmpl", opts),
		newMakeSingleCmd("repository", "Generate a new data access repository", "repository.go.tmpl", opts),
		newMakeSingleCmd("model", "Generate a new domain model struct", "model.go.tmpl", opts),
		newMakeSingleCmd("routes", "Generate a new route registration file", "routes.go.tmpl", opts),
		newMakeSingleCmd("middleware", "Generate a new HTTP middleware function", "middleware.go.tmpl", opts),
		newMakeSingleCmd("job", "Generate a new background job worker", "job.go.tmpl", opts),
		newMakeSingleCmd("test", "Generate a new test suite for a component", "test.go.tmpl", opts),
		newMakeMigrationCmd(opts),
	)

	return makeCmd
}

func newMakeAppCmd(opts *makeOptions) *cobra.Command {
	return &cobra.Command{
		Use:               "app [name]",
		Aliases:           []string{"feature", "module"},
		Short:             "Generate a complete application slice (model, repository, service, controller, routes, test)",
		Example:           `  bourbon make app orders`,
		Args:              cobra.MaximumNArgs(1),
		ValidArgsFunction: completeComponentNames,
		RunE: func(cmd *cobra.Command, args []string) error {
			name, err := resolveNameOrPrompt(cmd, args, opts.interactive, "Feature/module name", "orders")
			if err != nil {
				return err
			}

			rootDir, manifest, err := config.FindProjectRoot(".")
			if err != nil {
				return err
			}

			eng := generator.New()
			specs := []struct {
				kind string
				tmpl string
			}{
				{"model", "model.go.tmpl"},
				{"repository", "repository.go.tmpl"},
				{"service", "service.go.tmpl"},
				{"controller", "controller.go.tmpl"},
				{"routes", "routes.go.tmpl"},
				{"test", "test.go.tmpl"},
			}

			var generated []string
			for _, spec := range specs {
				rel, writeErr := generateComponent(rootDir, manifest, eng, spec.kind, spec.tmpl, name, opts)
				if writeErr != nil {
					return fmt.Errorf("failed generating %s: %w", spec.kind, writeErr)
				}
				generated = append(generated, rel)
			}

			cmd.Printf("Generated feature '%s' (%s structure):\n", name, manifest.Project.Structure)
			for _, f := range generated {
				cmd.Printf("  - %s\n", f)
			}
			return nil
		},
	}
}

func newMakeSingleCmd(kind, short, tmplName string, opts *makeOptions) *cobra.Command {
	return &cobra.Command{
		Use:               kind + " [name]",
		Short:             short,
		Example:           fmt.Sprintf("  bourbon make %s orders\n  bourbon make %s -i", kind, kind),
		Args:              cobra.MaximumNArgs(1),
		ValidArgsFunction: completeComponentNames,
		RunE: func(cmd *cobra.Command, args []string) error {
			name, err := resolveNameOrPrompt(cmd, args, opts.interactive, kind+" name", "orders")
			if err != nil {
				return err
			}

			rootDir, manifest, err := config.FindProjectRoot(".")
			if err != nil {
				return err
			}

			eng := generator.New()
			rel, err := generateComponent(rootDir, manifest, eng, kind, tmplName, name, opts)
			if err != nil {
				return err
			}
			cmd.Printf("Created %s: %s\n", kind, rel)
			return nil
		},
	}
}

func generateComponent(rootDir string, manifest *config.Manifest, eng *generator.Engine, kind, tmplName, rawName string, opts *makeOptions) (string, error) {
	target := layout.Resolve(rootDir, manifest, kind, rawName, opts.to, opts.pkg)

	tmplStr, err := templates.Load(rootDir, tmplName)
	if err != nil {
		return "", err
	}

	code, err := eng.RenderGo(tmplStr, target)
	if err != nil {
		return "", fmt.Errorf("failed rendering %s: %w", kind, err)
	}

	if err := eng.WriteFile(target.AbsPath, code, opts.force); err != nil {
		return "", err
	}
	return filepath.FromSlash(target.RelPath), nil
}

func newMakeMigrationCmd(opts *makeOptions) *cobra.Command {
	return &cobra.Command{
		Use:        "migration [name]",
		Short:      "Generate a new SQL migration file (deprecated: use 'bourbon db makemigrations')",
		Hidden:     true,
		Deprecated: "use 'bourbon db makemigrations' instead",
		Args:       cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			name := "migration"
			if len(args) > 0 && args[0] != "" {
				name = args[0]
			}

			rootDir, manifest, err := config.FindProjectRoot(".")
			if err != nil {
				return err
			}

			migRel := manifest.Paths.MigrationsDir
			if opts.to != "" {
				migRel = opts.to
			}
			if migRel == "" {
				migRel = filepath.Join("db", "migrations")
			}

			migDir := filepath.Join(rootDir, filepath.FromSlash(migRel))
			dest, err := migrator.CreateGo(migDir, name)
			if err != nil {
				return fmt.Errorf("failed creating migration: %w", err)
			}

			relDest, err := filepath.Rel(rootDir, dest)
			if err != nil {
				relDest = dest
			}
			cmd.Printf("Created migration: %s\n", relDest)
			return nil
		},
	}
}

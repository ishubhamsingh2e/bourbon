package commands

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"

	"github.com/ishubhamsingh2e/bourbon/cli/internal/config"
	"github.com/spf13/cobra"
)

func newInitCmd() *cobra.Command {
	var (
		structure     string
		entrypoint    string
		migrationsDir string
		force         bool
		interactive   bool
		workspace     bool
	)

	initCmd := &cobra.Command{
		Use:   "init",
		Short: "Initialize a bourbon.yaml manifest in an existing Go project",
		Long:  "Scan an existing Go repository to detect go.mod module path, main entrypoint, migrations folder, and folder layout, then write bourbon.yaml.",
		Example: `  bourbon project init
  bourbon init --structure=hexagonal --entrypoint=./cmd/api
  bourbon init -i`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			rootDir, _, err := config.FindProjectRoot(".")
			if err != nil {
				cwd, wdErr := os.Getwd()
				if wdErr != nil {
					return wdErr
				}
				rootDir = cwd
			}

			manifestPath := filepath.Join(rootDir, "bourbon.yaml")
			if !force {
				if _, err := os.Stat(manifestPath); err == nil {
					return fmt.Errorf("bourbon.yaml already exists in %s (pass --force to overwrite)", rootDir)
				}
			}

			m := config.InferManifest(rootDir)
			if interactive && isInteractiveInput(cmd, true) {
				r := bufio.NewReader(cmd.InOrStdin())
				out := cmd.OutOrStdout()
				if s, pErr := promptChoice(r, out, "Architecture structure", []string{"feature", "layered", "hexagonal", "minimal"}, m.Project.Structure); pErr == nil {
					structure = s
				}
				if e, pErr := promptLine(r, out, "Go main entrypoint", m.Project.Entrypoint); pErr == nil {
					entrypoint = e
				}
				if mg, pErr := promptLine(r, out, "Migrations directory", m.Paths.MigrationsDir); pErr == nil {
					migrationsDir = mg
				}
				if !workspace {
					workspace = promptConfirm(r, out, "Initialize Go workspace (go.work)?", false)
				}
			}

			if structure != "" {
				overridden := config.DefaultManifest(m.Project.Name, m.Project.GoModule, m.Project.Profile, structure)
				overridden.Project.Entrypoint = m.Project.Entrypoint
				overridden.Project.MigrateCmd = m.Project.MigrateCmd
				overridden.Paths.MigrationsDir = m.Paths.MigrationsDir
				m = overridden
			}
			if entrypoint != "" {
				m.Project.Entrypoint = entrypoint
			}
			if migrationsDir != "" {
				m.Paths.MigrationsDir = migrationsDir
			}

			if err := os.WriteFile(manifestPath, []byte(m.FormatYAML()), 0644); err != nil {
				return fmt.Errorf("failed writing bourbon.yaml: %w", err)
			}

			if workspace {
				if _, wErr := ensureGoWorkspace(rootDir, "."); wErr != nil {
					return wErr
				}
			}

			cmd.Printf("Initialized %s (structure=%s, entrypoint=%s, migrations=%s)\n",
				manifestPath, m.Project.Structure, m.Project.Entrypoint, m.Paths.MigrationsDir)
			return nil
		},
	}

	initCmd.Flags().StringVar(&structure, "structure", "", "Override detected layout preset (feature, layered, hexagonal, minimal)")
	initCmd.Flags().StringVar(&entrypoint, "entrypoint", "", "Override Go main package entrypoint (e.g. ./cmd/api)")
	initCmd.Flags().StringVar(&migrationsDir, "migrations", "", "Override migrations directory (e.g. sql/migrations)")
	initCmd.Flags().BoolVarP(&force, "force", "f", false, "Overwrite existing bourbon.yaml")
	initCmd.Flags().BoolVarP(&interactive, "interactive", "i", false, "Prompt interactively to confirm detected settings")
	initCmd.Flags().BoolVarP(&workspace, "workspace", "w", false, "Initialize or update go.work at project root")
	_ = initCmd.RegisterFlagCompletionFunc("structure", completeFrom("feature", "layered", "hexagonal", "minimal"))
	return initCmd
}

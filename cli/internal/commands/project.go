package commands

import (
	"fmt"

	"github.com/ishubhamsingh2e/bourbon/cli/internal/config"
	"github.com/ishubhamsingh2e/bourbon/cli/internal/layout"
	"github.com/spf13/cobra"
)

func newProjectCmd() *cobra.Command {
	projCmd := &cobra.Command{
		Use:   "project",
		Short: "Create, initialize, and inspect Bourbon projects",
		Long:  "Manage project creation, manifest initialization in existing Go repositories, and layout resolution inspection.",
	}
	configureGroup(projCmd, "workflows", `  bourbon project new
  bourbon project new shop-api --structure=hexagonal --db=sqlite
  bourbon project init
  bourbon project info`)

	projCmd.AddCommand(
		newNewCmd(),
		newInitCmd(),
		newProjectInfoCmd(),
	)

	return projCmd
}

func newProjectInfoCmd() *cobra.Command {
	return &cobra.Command{
		Use:     "info",
		Short:   "Inspect detected project root, manifest settings, and resolved component paths",
		Example: `  bourbon project info`,
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			rootDir, m, err := config.FindProjectRoot(".")
			if err != nil {
				return err
			}

			cmd.Printf("Project Root:  %s\n", rootDir)
			cmd.Printf("Name:          %s\n", m.Project.Name)
			cmd.Printf("Go Module:     %s\n", m.Project.GoModule)
			cmd.Printf("Structure:     %s\n", m.Project.Structure)
			cmd.Printf("Entrypoint:    %s\n", m.Project.Entrypoint)
			cmd.Printf("Migrations:    %s\n", m.Paths.MigrationsDir)
			cmd.Println("Resolved sample layout (for 'sample'):")
			for _, kind := range []string{"model", "repository", "service", "controller", "routes", "test"} {
				t := layout.Resolve(rootDir, m, kind, "sample", "", "")
				cmd.Printf("  %-11s -> %s (package %s)\n", fmt.Sprintf("%s:", kind), t.RelPath, t.Package)
			}
			return nil
		},
	}
}

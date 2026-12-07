package commands

import (
	"fmt"
	"os/exec"
	"path/filepath"

	"github.com/ishubhamsingh2e/bourbon/cli/internal/config"
	"github.com/spf13/cobra"
)

func newBuildCmd() *cobra.Command {
	var dryRun bool
	var output string
	var mainPkg string

	buildCmd := &cobra.Command{
		Use:   "build",
		Short: "Compile production binary with embedded assets and optimizations",
		Long:  "Build an optimized release binary from your configured entrypoint (or --main override) without altering caller relative output paths.",
		Example: `  bourbon app build
  bourbon app build --main ./cmd/api -o bin/api`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			rootDir, manifest, err := config.FindProjectRoot(".")
			if err != nil || rootDir == "" {
				rootDir = "."
			}

			entrypoint := mainPkg
			if entrypoint == "" && manifest != nil && manifest.Project.Entrypoint != "" {
				entrypoint = manifest.Project.Entrypoint
			}
			if entrypoint == "" {
				entrypoint = "."
			}

			cmd.Printf("Building Bourbon production binary (%s)...\n", entrypoint)

			if dryRun {
				cmd.Println("Build dry-run completed.")
				return nil
			}

			absOutput, err := filepath.Abs(output)
			if err != nil {
				absOutput = output
			}

			buildArgs := []string{"build", "-ldflags=-s -w", "-o", absOutput, entrypoint}
			c := exec.Command("go", buildArgs...)
			c.Dir = rootDir
			c.Stdout = cmd.OutOrStdout()
			c.Stderr = cmd.OutOrStderr()

			if err := c.Run(); err != nil {
				return fmt.Errorf("error building binary: %w", err)
			}

			cmd.Printf("Production binary compiled successfully: %s\n", output)
			return nil
		},
	}

	buildCmd.Flags().BoolVar(&dryRun, "dry-run", false, "Simulate build without compiling")
	buildCmd.Flags().StringVarP(&output, "output", "o", "bin/app", "Target executable path")
	buildCmd.Flags().StringVar(&mainPkg, "main", "", "Override Go main package entrypoint (e.g. ./cmd/api)")
	return buildCmd
}

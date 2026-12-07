package commands

import (
	"fmt"
	"os/exec"

	"github.com/ishubhamsingh2e/bourbon/cli/internal/config"
	"github.com/spf13/cobra"
)

func newTestCmd() *cobra.Command {
	var dryRun bool

	testCmd := &cobra.Command{
		Use:   "test [packages...]",
		Short: "Run test suite with race detector and coverage analysis",
		Example: `  bourbon app test
  bourbon test ./internal/modules/...`,
		RunE: func(cmd *cobra.Command, args []string) error {
			rootDir, _, _ := config.FindProjectRoot(".")
			cmd.Println("Running test suite with race detector...")

			if dryRun {
				cmd.Println("Test dry-run completed.")
				return nil
			}

			testArgs := append([]string{"test", "-v", "-race", "-cover"}, args...)
			if len(args) == 0 {
				testArgs = append(testArgs, "./...")
			}
			c := exec.Command("go", testArgs...)
			if rootDir != "" {
				c.Dir = rootDir
			}
			c.Stdout = cmd.OutOrStdout()
			c.Stderr = cmd.OutOrStderr()

			if err := c.Run(); err != nil {
				return fmt.Errorf("tests failed: %w", err)
			}

			return nil
		},
	}

	testCmd.Flags().BoolVar(&dryRun, "dry-run", false, "Simulate test execution")
	return testCmd
}

func newDoctorCmd() *cobra.Command {
	return &cobra.Command{
		Use:     "doctor",
		Short:   "Inspect development environment, Go version, and required tools",
		Example: `  bourbon system doctor`,
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			cmd.Println("Bourbon Environment Diagnostics:")
			cmd.Printf("  [✓] Bourbon CLI: v%s\n", Version)

			goPath, err := exec.LookPath("go")
			if err != nil {
				cmd.PrintErrln("  [✗] Go toolchain: NOT FOUND")
				return fmt.Errorf("go toolchain not found")
			}
			cmd.Printf("  [✓] Go toolchain: %s\n", goPath)

			if rootDir, manifest, err := config.FindProjectRoot("."); err == nil {
				cmd.Printf("  [✓] Project Manifest: %s (%s, %s)\n", rootDir, manifest.Project.Name, manifest.Project.Structure)
			} else {
				cmd.Println("  [-] Project Manifest: none in current directory")
			}

			cmd.Println("All systems operational.")
			return nil
		},
	}
}

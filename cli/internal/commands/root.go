// Package commands implements all Bourbon CLI subcommands.
package commands

import (
	"io"
	"os"

	"github.com/spf13/cobra"
)

var Version = "0.0.1"

// NewRootCmd constructs the primary Bourbon CLI root command.
func NewRootCmd() *cobra.Command {
	rootCmd := &cobra.Command{
		Use:   "bourbon",
		Short: "Bourbon CLI - The High-Performance Go Full-Stack Framework",
		Long:  "Bourbon CLI provides unified workflows for scaffolding projects, generating components, managing SQL migrations, and running dev/build pipelines across any Go repository structure.",
		Example: `  bourbon project new
  bourbon db makemigrations create_orders_table
  bourbon db migrate
  bourbon make app orders
  bourbon app dev`,
		Version:      Version,
		SilenceUsage: true,
	}
	rootCmd.CompletionOptions.DisableDefaultCmd = true

	rootCmd.AddGroup(
		&cobra.Group{ID: "workflows", Title: "Core Workflows:"},
		&cobra.Group{ID: "tooling", Title: "System & Tooling:"},
		&cobra.Group{ID: "shortcuts", Title: "Shortcuts:"},
	)

	// Canonical grouped hierarchy
	rootCmd.AddCommand(
		newProjectCmd(),
		newAppCmd(),
		newMakeCmd(),
		newDBCmd(),
		newSystemCmd(),
	)

	// Ergonomic top-level shortcuts delegating to the canonical command factories
	withGroup := func(c *cobra.Command, groupID string) *cobra.Command {
		c.GroupID = groupID
		return c
	}
	rootCmd.AddCommand(
		withGroup(newNewCmd(), "shortcuts"),
		withGroup(newInitCmd(), "shortcuts"),
		withGroup(newDevCmd(), "shortcuts"),
		withGroup(newBuildCmd(), "shortcuts"),
		withGroup(newTestCmd(), "shortcuts"),
		withGroup(newDoctorCmd(), "shortcuts"),
		withGroup(newCompletionCmd(), "shortcuts"),
		newMigrateCmd(), // hidden deprecated alias -> bourbon db
	)

	return rootCmd
}

// Runner provides a programmatic execution harness for CLI commands and interactive prompts.
type Runner struct {
	stdin  io.Reader
	stdout io.Writer
	stderr io.Writer
}

// NewRunner creates a command runner reading from os.Stdin and writing to stdout/stderr.
func NewRunner(stdout, stderr io.Writer) *Runner {
	return NewRunnerWithInput(os.Stdin, stdout, stderr)
}

// NewRunnerWithInput creates a command runner with explicit stdin, stdout, and stderr streams.
func NewRunnerWithInput(stdin io.Reader, stdout, stderr io.Writer) *Runner {
	if stdin == nil {
		stdin = os.Stdin
	}
	if stdout == nil {
		stdout = os.Stdout
	}
	if stderr == nil {
		stderr = os.Stderr
	}
	return &Runner{
		stdin:  stdin,
		stdout: stdout,
		stderr: stderr,
	}
}

// Run executes the CLI with the provided arguments and returns an exit code.
func (r *Runner) Run(args []string) int {
	cmd := NewRootCmd()
	cmd.SetArgs(args)
	cmd.SetIn(r.stdin)
	cmd.SetOut(r.stdout)
	cmd.SetErr(r.stderr)

	if err := cmd.Execute(); err != nil {
		return 1
	}
	return 0
}

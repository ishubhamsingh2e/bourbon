package commands

import (
	"fmt"

	"github.com/spf13/cobra"
)

func newSystemCmd() *cobra.Command {
	sysCmd := &cobra.Command{
		Use:   "system",
		Short: "Environment diagnostics and shell autocompletion setup",
		Long:  "Inspect toolchain readiness and generate shell autocompletion scripts for bash, zsh, fish, and powershell.",
	}
	configureGroup(sysCmd, "tooling", `  bourbon system doctor
  bourbon system completion zsh`)

	sysCmd.AddCommand(
		newDoctorCmd(),
		newCompletionCmd(),
	)

	return sysCmd
}

func newCompletionCmd() *cobra.Command {
	compCmd := &cobra.Command{
		Use:   "completion [bash|zsh|fish|powershell]",
		Short: "Generate shell autocompletion script",
		Long: `Generate shell autocompletion scripts for Bourbon CLI subcommands, flags, and workspace names.

Examples:
  # Zsh:
  source <(bourbon completion zsh)
  # Or persist for zsh sessions:
  bourbon completion zsh > "${fpath[1]}/_bourbon"

  # Bash:
  source <(bourbon completion bash)

  # Fish:
  bourbon completion fish | source
`,
		DisableFlagsInUseLine: true,
		ValidArgs:             []string{"bash", "zsh", "fish", "powershell"},
		Args:                  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 {
				return cmd.Help()
			}
			root := cmd.Root()
			out := cmd.OutOrStdout()
			switch args[0] {
			case "bash":
				return root.GenBashCompletionV2(out, true)
			case "zsh":
				return root.GenZshCompletion(out)
			case "fish":
				return root.GenFishCompletion(out, true)
			case "powershell":
				return root.GenPowerShellCompletionWithDesc(out)
			default:
				return fmt.Errorf("unsupported shell %q (supported: bash, zsh, fish, powershell)", args[0])
			}
		},
	}
	return compCmd
}

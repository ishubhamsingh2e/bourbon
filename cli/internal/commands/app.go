package commands

import "github.com/spf13/cobra"

func newAppCmd() *cobra.Command {
	appCmd := &cobra.Command{
		Use:   "app",
		Short: "Run live dev server, compile production binaries, and execute tests",
		Long:  "Manage the runtime lifecycle of your Bourbon application regardless of Go entrypoint layout.",
	}
	configureGroup(appCmd, "workflows", `  bourbon app dev
  bourbon app dev --main ./cmd/api
  bourbon app build -o bin/server
  bourbon app test`)

	appCmd.AddCommand(
		newDevCmd(),
		newBuildCmd(),
		newTestCmd(),
	)

	return appCmd
}

package cmd

import (
	"github.com/spf13/cobra"

	"github.com/nuonco/nuon/bins/nuon-local/internal/compose"
)

var logsCmd = &cobra.Command{
	Use:   "logs [service]",
	Short: "Tail logs for a service in the local stack",
	Args:  cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		paths, err := resolvePaths()
		if err != nil {
			return err
		}
		var svc string
		if len(args) == 1 {
			svc = args[0]
		}
		return compose.Runner{Paths: paths}.Logs(cmd.Context(), svc)
	},
}

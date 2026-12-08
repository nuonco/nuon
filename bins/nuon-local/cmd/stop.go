package cmd

import (
	"github.com/spf13/cobra"

	"github.com/nuonco/nuon/bins/nuon-local/internal/compose"
)

var stopCmd = &cobra.Command{
	Use:   "stop",
	Short: "Stop local containers while keeping volumes and config",
	RunE: func(cmd *cobra.Command, args []string) error {
		paths, err := resolvePaths()
		if err != nil {
			return err
		}
		stopOIDC(paths.StateDir)
		return compose.Runner{Paths: paths}.Stop(cmd.Context())
	},
}

package cmd

import (
	"github.com/spf13/cobra"

	"github.com/nuonco/nuon/bins/nuon-local/internal/compose"
)

var statusCmd = &cobra.Command{
	Use:   "status",
	Short: "Show health, versions, and URLs for the local stack",
	RunE: func(cmd *cobra.Command, args []string) error {
		paths, err := resolvePaths()
		if err != nil {
			return err
		}
		return compose.Runner{Paths: paths}.Status(cmd.Context())
	},
}

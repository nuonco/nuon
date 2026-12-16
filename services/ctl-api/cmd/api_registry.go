package cmd

import (
	"github.com/spf13/cobra"
	"go.uber.org/fx"

	"github.com/nuonco/nuon/services/ctl-api/internal/fxmodules"
)

func (c *cli) registerRegistryAPI() error {
	cmd := &cobra.Command{
		Use:   "api-registry",
		Short: "run only the OCI registry",
		Run:   c.runRegistryAPI,
	}
	rootCmd.AddCommand(cmd)
	return nil
}

func (c *cli) runRegistryAPI(cmd *cobra.Command, _ []string) {
	fx.New(fxmodules.OCIRegistryModule).Run()
}

package cmd

import (
	"fmt"
	"time"

	"github.com/spf13/cobra"
	"go.uber.org/fx"

	"github.com/nuonco/nuon/services/ctl-api/internal"
	"github.com/nuonco/nuon/services/ctl-api/internal/fxmodules"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/ociregistrytoken"
)

func (c *cli) registerRegistryAPI() error {
	cmd := &cobra.Command{
		Use:   "api-registry",
		Short: "run only the OCI registry",
		Run:   c.runRegistryAPI,
	}
	cmd.AddCommand(registryTokenCmd())
	rootCmd.AddCommand(cmd)
	return nil
}

func (c *cli) runRegistryAPI(cmd *cobra.Command, _ []string) {
	fx.New(fxmodules.OCIRegistryModule).Run()
}

func registryTokenCmd() *cobra.Command {
	var actions []string
	cmd := &cobra.Command{
		Use:   "token <repository>",
		Short: "print a password for logging in to one repository, valid for an hour",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := internal.NewConfig()
			if err != nil {
				return err
			}
			signer, err := ociregistrytoken.New(cfg.EmbeddedRegistryTokenSecret)
			if err != nil {
				return err
			}
			token, err := signer.Issue(args[0], time.Hour, actions...)
			if err != nil {
				return err
			}
			_, err = fmt.Fprintln(cmd.OutOrStdout(), token)
			return err
		},
	}
	cmd.Flags().StringSliceVar(&actions, "actions", []string{ociregistrytoken.ActionPull}, "pull, push, delete")
	return cmd
}

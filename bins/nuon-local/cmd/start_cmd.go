package cmd

import (
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/spf13/cobra"

	"github.com/nuonco/nuon/bins/nuon-local/internal/compose"
	"github.com/nuonco/nuon/bins/nuon-local/internal/config"
	"github.com/nuonco/nuon/bins/nuon-local/internal/sso"
)

var flagSkipSSO bool

var startCmd = &cobra.Command{
	Use:   "start",
	Short: "Create local config if needed, then start the nuon-local Docker services",
	RunE: func(cmd *cobra.Command, args []string) error {
		paths, err := resolvePaths()
		if err != nil {
			return err
		}

		opts, err := envOptionsFromFlags(false)
		if err != nil {
			return err
		}
		if err := prepareStack(paths, opts); err != nil {
			return err
		}

		runner := compose.Runner{Paths: paths}
		if err := runner.Preflight(cmd.Context()); err != nil {
			return err
		}

		localStorage, err := config.EnvFileUsesLocalStorage(paths.EnvFile)
		if err != nil {
			return err
		}
		skipSSO := flagSkipSSO || localStorage

		if !skipSSO {
			if err := sso.Ensure(cmd.Context(), ""); err != nil {
				return err
			}
		}

		if err := runner.Up(cmd.Context()); err != nil {
			return err
		}

		fmt.Printf("\nnuon-local is running (OrbStack group: %s):\n", compose.ProjectName)
		fmt.Printf("  Dashboard:   http://localhost:4000\n")
		fmt.Printf("  Auth / OIDC: http://localhost:8084 (issuer: http://oidc.localtest.me:5556/default)\n")
		fmt.Printf("  API:         http://localhost:8081\n")
		fmt.Printf("  Temporal UI: http://localhost:8233\n")
		fmt.Printf("  Logs:        /tmp/nuon_local/<service>.log\n\n")

		if skipSSO {
			return nil
		}

		ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		fmt.Println("Press Ctrl-C to stop watching AWS SSO. The containers keep running.")
		return sso.Watch(ctx, "")
	},
}

func init() {
	startCmd.Flags().BoolVar(&flagSkipSSO, "skip-sso", false, "do not check or refresh the AWS SSO session, and exit after starting the stack")
}

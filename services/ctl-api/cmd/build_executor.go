package cmd

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/spf13/cobra"
	"go.uber.org/zap"

	runnercontrolplane "github.com/nuonco/nuon/pkg/runner/controlplane"
)

func (c *cli) registerBuildExecutor() {
	rootCmd.AddCommand(&cobra.Command{
		Use:   "build-executor",
		Short: "run one isolated control-plane build job",
		Long: `Run a single control-plane build job outside the control plane.

The dispatcher supplies only the runner API URL, the org, job and execution IDs,
and a file holding the job's token. Everything else, including the plan and any
registry credentials, is fetched through the runner API with that token.`,
		Run: runBuildExecutor,
	})
}

func runBuildExecutor(_ *cobra.Command, _ []string) {
	l, err := zap.NewProduction()
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(2)
	}
	defer l.Sync()

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	cfg := runnercontrolplane.RemoteConfigFromEnv()
	l = l.With(zap.String("runner_job.id", cfg.JobID), zap.String("runner_job_execution.id", cfg.ExecutionID))
	if err := runnercontrolplane.RunRemote(ctx, l, cfg); err != nil {
		l.Error("build job failed", zap.Error(err))
		os.Exit(1)
	}
}

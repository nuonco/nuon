package controlplane

import (
	"context"
	"fmt"
	"os"
	"strings"

	"go.uber.org/zap"

	"github.com/nuonco/nuon/pkg/runner/errcapture"
	"github.com/nuonco/nuon/sdks/nuon-runner-go/models"
)

// The only inputs a dispatcher hands an isolated build executor.
const (
	EnvRunnerAPIURL        = "NUON_RUNNER_API_URL"
	EnvJobTokenFile        = "NUON_JOB_TOKEN_FILE"
	EnvOrgID               = "NUON_ORG_ID"
	EnvJobID               = "NUON_JOB_ID"
	EnvJobExecutionID      = "NUON_JOB_EXECUTION_ID"
	EnvManagedRegistryHost = "NUON_MANAGED_REGISTRY_HOST"

	DefaultJobTokenFile = "/var/run/nuon/job-token"
)

type RemoteConfig struct {
	RunnerAPIURL        string
	TokenFile           string
	OrgID               string
	JobID               string
	ExecutionID         string
	GitRef              string
	LogLevel            string
	ManagedRegistryHost string
}

func RemoteConfigFromEnv() RemoteConfig {
	tokenFile := os.Getenv(EnvJobTokenFile)
	if tokenFile == "" {
		tokenFile = DefaultJobTokenFile
	}
	return RemoteConfig{
		RunnerAPIURL:        os.Getenv(EnvRunnerAPIURL),
		TokenFile:           tokenFile,
		OrgID:               os.Getenv(EnvOrgID),
		JobID:               os.Getenv(EnvJobID),
		ExecutionID:         os.Getenv(EnvJobExecutionID),
		GitRef:              os.Getenv("GIT_REF"),
		LogLevel:            os.Getenv("LOG_LEVEL"),
		ManagedRegistryHost: os.Getenv(EnvManagedRegistryHost),
	}
}

// RunRemote executes one control-plane job outside the control plane, reporting
// every step through the runner API with the job's token.
func RunRemote(ctx context.Context, l *zap.Logger, cfg RemoteConfig) error {
	if cfg.ExecutionID == "" {
		return fmt.Errorf("%s is required", EnvJobExecutionID)
	}
	if err := RequireRestrictedEgress(ctx); err != nil {
		return err
	}
	token, err := os.ReadFile(cfg.TokenFile)
	if err != nil {
		return fmt.Errorf("unable to read job token: %w", err)
	}
	client, err := NewHTTPClient(cfg.RunnerAPIURL, strings.TrimSpace(string(token)), cfg.OrgID, cfg.JobID)
	if err != nil {
		return err
	}

	job, err := client.GetJob(ctx, cfg.JobID)
	if err != nil {
		return fmt.Errorf("unable to get job: %w", err)
	}
	executor, err := NewExecutor(client, l, Config{GitRef: cfg.GitRef, LogLevel: cfg.LogLevel, ManagedRegistryHost: cfg.ManagedRegistryHost})
	if err != nil {
		return fmt.Errorf("unable to create executor: %w", err)
	}

	ctx = errcapture.NewContext(ctx, errcapture.New())
	return executor.Execute(ctx, job, &models.AppRunnerJobExecution{ID: cfg.ExecutionID})
}

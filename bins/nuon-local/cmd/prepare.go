package cmd

import (
	"fmt"
	"os"

	"github.com/nuonco/nuon/bins/nuon-local/internal/config"
)

// prepareStack extracts embedded compose assets (unless overridden) and writes
// ~/.nuon-local/.env when missing. Local storage is the default: embedded
// registry + filesystem blobs, with a throwaway GitHub App key so ctl-api boots.
// Pass AWS / GitHub / tunnel fields on opts (or matching NUON_LOCAL_* env vars)
// only when overriding that default.
func prepareStack(paths config.Paths, opts config.EnvOptions) error {
	if flagComposeFile == "" && os.Getenv(config.EnvComposeFile) == "" {
		if err := config.ExtractAssets(paths.StateDir); err != nil {
			return fmt.Errorf("extract stack files: %w", err)
		}
	}
	if err := config.EnsureEnv(paths, opts); err != nil {
		return err
	}
	return nil
}

func envOptionsFromFlags(force bool) (config.EnvOptions, error) {
	var ghAppKey string
	if flagGitHubAppKeyFile != "" {
		data, err := os.ReadFile(expandHome(flagGitHubAppKeyFile))
		if err != nil {
			return config.EnvOptions{}, fmt.Errorf("read --github-app-key-file: %w", err)
		}
		ghAppKey = string(data)
	}

	opts := config.EnvOptions{
		ImageVersion:         imageVersion(),
		CTLAPIImage:          flagCTLAPIImage,
		DashboardUIImage:     flagDashboardUIImage,
		RunnerImage:          flagRunnerImage,
		DisableTailscale:     flagDisableTailscale,
		TunnelURL:            flagTunnelURL,
		Force:                force,
		AWSAccountID:         flagAWSAccountID,
		AWSRegion:            flagAWSRegion,
		BlobStorageBucket:    flagBlobStorageBucket,
		CFNTemplateBucket:    flagCFNTemplateBucket,
		ManagementIAMRoleARN: flagManagementIAMRoleARN,
		GitHubAppID:          flagGitHubAppID,
		GitHubAppKey:         ghAppKey,
	}
	return opts, nil
}

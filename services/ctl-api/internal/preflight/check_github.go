package preflight

import (
	"context"
	"fmt"
	"strconv"

	"github.com/go-playground/validator/v10"

	internal "github.com/nuonco/nuon/services/ctl-api/internal"
	ctlgithub "github.com/nuonco/nuon/services/ctl-api/internal/pkg/github"
)

var githubCheck = Check{
	Name:        "github",
	Description: "github app credentials",

	Fields: func(cfg *internal.Config) []Field {
		configured := cfg.HasGitHubApp()
		return []Field{
			{Name: "github_app_id", Value: cfg.GithubAppID, Required: configured},
			{Name: "github_app_key", Value: cfg.GithubAppKey, Required: configured, Secret: true},
			{Name: "github_app_key_secret_name", Value: cfg.GithubAppKeySecretName},
			{Name: "github_app_client_id", Value: cfg.GithubAppClientID, Required: configured && !cfg.DisableVCSConnectionOwnershipCheck},
			{Name: "github_app_client_secret", Value: cfg.GithubAppClientSecret, Required: configured && !cfg.DisableVCSConnectionOwnershipCheck, Secret: true},
			{Name: "disable_vcs_connection_ownership_check", Value: strconv.FormatBool(cfg.DisableVCSConnectionOwnershipCheck)},
			{Name: "integration_github_install_id", Value: cfg.IntegrationGithubInstallID},
		}
	},

	Probe: func(_ context.Context, cfg *internal.Config) (string, error) {
		if !cfg.HasGitHubApp() {
			return "github app not configured", nil
		}
		if _, err := ctlgithub.New(validator.New(), cfg); err != nil {
			return "", fmt.Errorf("invalid github app credentials: %w", err)
		}

		return fmt.Sprintf("app key valid %s",
			summary("app_id", cfg.GithubAppID)), nil
	},
}

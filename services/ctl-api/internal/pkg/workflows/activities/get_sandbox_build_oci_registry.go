package activities

import (
	"context"
	"fmt"
	"strings"

	"github.com/nuonco/nuon/pkg/aws/credentials"
	azurecredentials "github.com/nuonco/nuon/pkg/azure/credentials"
	"github.com/nuonco/nuon/pkg/plugins/configs"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/orgregistry"
)

type GetSandboxBuildOCIRegistryRequest struct {
	AppID string `json:"app_id" validate:"required"`
	// Build marks a request for the build's push destination rather than for
	// pulling the artifact into a sandbox run.
	Build bool `json:"build,omitempty"`
}

// GetSandboxBuildOCIRegistry lives in the shared activity set because both the
// apps namespace (building the sandbox artifact) and the installs namespace
// (resolving it when planning a sandbox run) schedule it. Activities are
// registered per worker, so an apps-only registration is invisible to installs
// until it is called.
//
// @temporal-gen-v2 activity
// @start-to-close-timeout 30s
func (a *Activities) GetSandboxBuildOCIRegistry(ctx context.Context, req GetSandboxBuildOCIRegistryRequest) (*configs.OCIRegistryRepository, error) {
	var currentApp app.App
	if res := a.db.WithContext(ctx).
		Preload("Repository").
		Preload("Org").
		First(&currentApp, "id = ?", req.AppID); res.Error != nil {
		return nil, fmt.Errorf("unable to get app %s: %w", req.AppID, res.Error)
	}

	if currentApp.Repository.InNuonRegistry() || (req.Build && orgregistry.ManagedBuildDestination(a.cfg, currentApp.Org)) {
		client := orgregistry.New(a.v, a.db, a.cfg)
		if req.Build {
			return client.InternalRepository(ctx, currentApp.ID)
		}
		return client.Repository(ctx, currentApp.ID)
	}

	cfg := &configs.OCIRegistryRepository{
		Repository: currentApp.Repository.RepositoryURI,
		Region:     currentApp.Repository.Region,
	}

	switch a.cfg.CloudProvider {
	case string(app.CloudPlatformGCP):
		cfg.RegistryType = configs.OCIRegistryTypeGAR
		if idx := strings.Index(currentApp.Repository.RepositoryURI, "/"); idx != -1 {
			cfg.LoginServer = currentApp.Repository.RepositoryURI[:idx]
		}
	case string(app.CloudPlatformAzure):
		cfg.RegistryType = configs.OCIRegistryTypeACR
		cfg.LoginServer = a.cfg.ManagementACRRegistryURL
		cfg.ACRAuth = &azurecredentials.Config{
			UseDefault: true,
		}
	default:
		cfg.RegistryType = configs.OCIRegistryTypeECR
		cfg.ECRAuth = &credentials.Config{
			Region: currentApp.Repository.Region,
			AssumeRole: &credentials.AssumeRoleConfig{
				RoleARN:     a.cfg.ManagementIAMRoleARN,
				SessionName: "sandbox-build",
			},
		}
	}

	return cfg, nil
}

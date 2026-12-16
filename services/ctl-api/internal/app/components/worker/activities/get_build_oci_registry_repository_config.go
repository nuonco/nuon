package activities

import (
	"context"
	"strings"

	"github.com/pkg/errors"

	"github.com/nuonco/nuon/pkg/aws/credentials"
	azurecredentials "github.com/nuonco/nuon/pkg/azure/credentials"
	"github.com/nuonco/nuon/pkg/plugins/configs"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/orgregistry"
)

type GetComponentOCIRegistryRepository struct {
	ComponentID string `validate:"required"`
}

// @temporal-gen-v2 activity
// @by-field ComponentID
func (a *Activities) GetComponentOCIRegistryRepository(ctx context.Context, req *GetComponentOCIRegistryRepository) (*configs.OCIRegistryRepository, error) {
	comp, err := a.helpers.GetComponent(ctx, req.ComponentID)
	if err != nil {
		return nil, errors.Wrap(err, "unable to get component")
	}

	compApp, err := a.getApp(ctx, comp.AppID)
	if err != nil {
		return nil, errors.Wrap(err, "unable to get app")
	}

	if compApp.Repository.InNuonRegistry() || orgregistry.ManagedBuildDestination(a.cfg, compApp.Org) {
		return orgregistry.New(a.v, a.db, a.cfg).InternalRepository(ctx, compApp.ID)
	}

	cfg := &configs.OCIRegistryRepository{
		Repository: compApp.Repository.RepositoryURI,
		Region:     compApp.Repository.Region,
	}

	switch a.cfg.CloudProvider {
	case string(app.CloudPlatformGCP):
		cfg.RegistryType = configs.OCIRegistryTypeGAR
		// LoginServer is the GAR host (e.g. "us-central1-docker.pkg.dev")
		if idx := strings.Index(compApp.Repository.RepositoryURI, "/"); idx != -1 {
			cfg.LoginServer = compApp.Repository.RepositoryURI[:idx]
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
			Region: compApp.Repository.Region,
			AssumeRole: &credentials.AssumeRoleConfig{
				RoleARN:     a.cfg.ManagementIAMRoleARN,
				SessionName: "component-build",
			},
		}
	}

	return cfg, nil
}

func (a *Activities) getApp(ctx context.Context, appID string) (*app.App, error) {
	var currentApp app.App
	if res := a.db.WithContext(ctx).
		Preload("Repository").
		Preload("Org").
		First(&currentApp, "id = ?", appID); res.Error != nil {
		return nil, errors.Wrap(res.Error, "unable to get app")
	}

	return &currentApp, nil
}

package activities

import (
	"context"
	"fmt"

	"github.com/nuonco/nuon/pkg/plugins/configs"
	"github.com/nuonco/nuon/services/ctl-api/internal"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/orgregistry"
)

type GetOrgRegistryRepositoryRequest struct {
	OrgID string `validate:"required"`
	AppID string `validate:"required"`
	Push  bool
}

// @temporal-gen-v2 activity
func (a *Activities) GetOrgRegistryRepository(ctx context.Context, req *GetOrgRegistryRepositoryRequest) (*configs.OCIRegistryRepository, error) {
	if req == nil || req.OrgID == "" || req.AppID == "" {
		return nil, fmt.Errorf("org id and app id are required")
	}

	client := orgregistry.New(a.v, a.db, a.cfg)
	cfg, err := client.Repository(ctx, req.AppID)
	if err != nil {
		return nil, err
	}
	inNuonRegistry, err := client.InNuonRegistry(ctx, req.AppID)
	if err != nil {
		return nil, err
	}
	if inNuonRegistry || !planEmbedsCredential(a.cfg) {
		return cfg, nil
	}

	cred, err := client.Mint(ctx, req.OrgID, req.AppID, req.Push)
	if err != nil {
		return nil, fmt.Errorf("unable to mint registry credential for plan: %w", err)
	}
	cfg.ManagedCredential = false
	cfg.OCIAuth = &configs.OCIRegistryAuth{
		Username: cred.Username,
		Password: cred.Password,
	}
	return cfg, nil
}

func planEmbedsCredential(cfg *internal.Config) bool {
	return cfg != nil && !cfg.IsGCP() && cfg.RunnerPlanRegistryCredentials
}

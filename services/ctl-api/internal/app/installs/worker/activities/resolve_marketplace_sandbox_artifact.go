package activities

import (
	"context"
	"fmt"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/routing"
)

type ResolveMarketplaceSandboxArtifactRequest struct {
	InstallID      string `validate:"required"`
	SandboxBuildID string `validate:"required"`
}

// @temporal-gen-v2 activity
// @max-retries 3
func (a *Activities) ResolveMarketplaceSandboxArtifact(ctx context.Context, req *ResolveMarketplaceSandboxArtifactRequest) (*ResolveMarketplaceOCIArtifactResponse, error) {
	ctx = routing.WithoutReplica(ctx)
	var install app.Install
	if err := a.db.WithContext(ctx).Where(app.Install{ID: req.InstallID}).First(&install).Error; err != nil {
		return nil, fmt.Errorf("unable to get install: %w", err)
	}
	if !app.IsAWSMarketplaceInstall(&install) {
		return &ResolveMarketplaceOCIArtifactResponse{}, nil
	}
	load := func() (*app.AppSandboxBuild, error) {
		var build app.AppSandboxBuild
		if err := a.db.WithContext(ctx).Where(app.AppSandboxBuild{ID: req.SandboxBuildID, OrgID: install.OrgID, AppID: install.AppID}).First(&build).Error; err != nil {
			return nil, fmt.Errorf("unable to get sandbox build: %w", err)
		}
		return &build, nil
	}
	build, err := load()
	if err != nil {
		return nil, err
	}
	if build.MarketplaceRepository == "" && build.MarketplaceChangeSetID == "" {
		return &ResolveMarketplaceOCIArtifactResponse{}, nil
	}
	if build.MarketplaceRepository == "" && !build.MarketplaceScanFailed {
		if err := a.refreshMarketplaceImageScan(ctx, &install, build.MarketplaceChangeSetID); err != nil {
			return nil, fmt.Errorf("unable to refresh AWS Marketplace scan: %w", err)
		}
		if build, err = load(); err != nil {
			return nil, err
		}
	}
	var cfg app.AppAWSMarketplaceConfig
	if err := a.db.WithContext(ctx).Where(app.AppAWSMarketplaceConfig{OrgID: install.OrgID, AppID: install.AppID, AppConfigID: install.AppConfigID}).First(&cfg).Error; err != nil {
		return nil, fmt.Errorf("unable to get AWS Marketplace config: %w", err)
	}
	res, err := marketplaceImageSource(&cfg, &app.ComponentBuild{
		ID: build.ID, MarketplaceRepository: build.MarketplaceRepository, MarketplaceDigest: build.MarketplaceDigest,
		MarketplaceChangeSetID: build.MarketplaceChangeSetID, MarketplaceScanFailed: build.MarketplaceScanFailed,
	})
	if err != nil {
		return nil, err
	}
	if res.Pending {
		return nil, fmt.Errorf("AWS Marketplace is still scanning change set %s, which includes the sandbox build; retry when it succeeds", res.ChangeSetID)
	}
	return res, nil
}

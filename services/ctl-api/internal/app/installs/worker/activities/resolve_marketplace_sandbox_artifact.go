package activities

import (
	"context"
	"fmt"
	"time"

	"go.temporal.io/sdk/workflow"
	"go.uber.org/zap"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/routing"
	statusactivities "github.com/nuonco/nuon/services/ctl-api/internal/pkg/workflows/status/activities"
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
			a.l.Warn("unable to refresh AWS Marketplace scan", zap.String("sandbox_build_id", build.ID), zap.Error(err))
			return &ResolveMarketplaceOCIArtifactResponse{Pending: true, ChangeSetID: build.MarketplaceChangeSetID, RefreshError: err.Error()}, nil
		}
		if build, err = load(); err != nil {
			return nil, err
		}
	}
	var cfg app.AppAWSMarketplaceConfig
	if err := a.db.WithContext(ctx).Where(app.AppAWSMarketplaceConfig{OrgID: install.OrgID, AppID: install.AppID, AppConfigID: install.AppConfigID}).First(&cfg).Error; err != nil {
		return nil, fmt.Errorf("unable to get AWS Marketplace config: %w", err)
	}
	return marketplaceImageSource(&cfg, &app.ComponentBuild{
		ID: build.ID, MarketplaceRepository: build.MarketplaceRepository, MarketplaceDigest: build.MarketplaceDigest,
		MarketplaceChangeSetID: build.MarketplaceChangeSetID, MarketplaceScanFailed: build.MarketplaceScanFailed,
	})
}

func WaitForMarketplaceSandboxArtifact(ctx workflow.Context, req *ResolveMarketplaceSandboxArtifactRequest, runID string, timeout time.Duration) (*ResolveMarketplaceOCIArtifactResponse, error) {
	return waitForMarketplaceSource(ctx, "sandbox run "+runID, timeout,
		func() (*ResolveMarketplaceOCIArtifactResponse, error) {
			return AwaitResolveMarketplaceSandboxArtifact(ctx, req)
		},
		func(description string, waiting bool) {
			if !waiting {
				return
			}
			if err := AwaitUpdateRunStatus(ctx, UpdateRunStatusRequest{
				RunID: runID, Status: app.SandboxRunStatusPlanning, StatusDescription: description, SkipStatusSync: true,
			}); err != nil {
				workflow.GetLogger(ctx).Warn("unable to report AWS Marketplace source", "sandbox_run_id", runID, "error", err)
			}
			if !logMarketplaceSource(ctx, description) {
				return
			}
			if err := statusactivities.AwaitUpdateRunStatusV2(ctx, statusactivities.UpdateRunStatusV2Request{
				RunID: runID, Status: app.SandboxRunStatusPlanning, StatusDescription: description, SkipStatusSync: true,
			}); err != nil {
				workflow.GetLogger(ctx).Warn("unable to report AWS Marketplace source", "sandbox_run_id", runID, "error", err)
			}
		})
}

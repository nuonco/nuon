package helpers

import (
	"context"
	"fmt"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/scopes"
)

func (h *Helpers) LatestMarketplaceRunnerImage(ctx context.Context, orgID, appID string) (*app.AppAWSMarketplaceRunnerImage, error) {
	if orgID == "" || appID == "" {
		return nil, fmt.Errorf("org and app IDs are required to look up the aws marketplace runner image")
	}
	var imgs []app.AppAWSMarketplaceRunnerImage
	if err := h.db.WithContext(ctx).
		Where(app.AppAWSMarketplaceRunnerImage{OrgID: orgID, AppID: appID}).
		Order("created_at DESC, id DESC").
		Limit(1).
		Find(&imgs).Error; err != nil {
		return nil, fmt.Errorf("unable to get aws marketplace runner image: %w", err)
	}
	if len(imgs) == 0 {
		return nil, nil
	}
	return &imgs[0], nil
}

// InstallRunnerImage returns the runner image URL and tag a new install runner
// starts with. AWS Marketplace installs use the seller's copy once one is recorded.
func (h *Helpers) InstallRunnerImage(ctx context.Context, install *app.Install) (string, string, error) {
	if app.IsAWSMarketplaceInstall(install) {
		img, err := h.LatestMarketplaceRunnerImage(ctx, install.OrgID, install.AppID)
		if err != nil {
			return "", "", err
		}
		if img != nil {
			return img.Repository, img.Tag, nil
		}
	}
	return h.runnerImageURLForPlatform(install.AppRunnerConfig.CloudPlatform), h.cfg.RunnerContainerImageTag, nil
}

// PointMarketplaceRunners moves the runners of the app's AWS Marketplace
// installs onto the seller's runner image. Runners pick it up the next time
// their container restarts.
func (h *Helpers) PointMarketplaceRunners(ctx context.Context, img *app.AppAWSMarketplaceRunnerImage) (int64, error) {
	if img.OrgID == "" || img.AppID == "" {
		return 0, fmt.Errorf("org and app IDs are required to point marketplace runners")
	}
	var installs []app.Install
	if err := h.db.WithContext(ctx).
		Model(&app.Install{}).
		Scopes(scopes.WithDisableViews).
		Select("id", "labels").
		Where(app.Install{OrgID: img.OrgID, AppID: img.AppID}).
		Scan(&installs).Error; err != nil {
		return 0, fmt.Errorf("unable to list installs: %w", err)
	}
	var installIDs []string
	for i := range installs {
		if app.IsAWSMarketplaceInstall(&installs[i]) {
			installIDs = append(installIDs, installs[i].ID)
		}
	}
	if len(installIDs) == 0 {
		return 0, nil
	}

	var groupIDs []string
	if err := h.db.WithContext(ctx).
		Model(&app.RunnerGroup{}).
		Where(app.RunnerGroup{OrgID: img.OrgID, Type: app.RunnerGroupTypeInstall}).
		Where("owner_id IN ?", installIDs).
		Pluck("id", &groupIDs).Error; err != nil {
		return 0, fmt.Errorf("unable to list install runner groups: %w", err)
	}
	if len(groupIDs) == 0 {
		return 0, nil
	}

	res := h.db.WithContext(ctx).
		Model(&app.RunnerGroupSettings{}).
		Where("runner_group_id IN ?", groupIDs).
		Updates(app.RunnerGroupSettings{ContainerImageURL: img.Repository, ContainerImageTag: img.Tag, BinaryVersion: img.Tag})
	if res.Error != nil {
		return 0, fmt.Errorf("unable to update runner group settings: %w", res.Error)
	}
	return res.RowsAffected, nil
}

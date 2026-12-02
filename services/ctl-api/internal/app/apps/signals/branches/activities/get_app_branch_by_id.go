package activities

import (
	"context"
	"errors"
	"fmt"

	"go.temporal.io/sdk/temporal"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
)

// @temporal-gen-v2 activity
// @start-to-close-timeout 1m
// @as-wrapper
// @wrapper-prefix AppBranches
// @by-field appBranchID
func (a *Activities) getAppBranchByID(ctx context.Context, appBranchID string) (*app.AppBranch, error) {
	var branch app.AppBranch
	res := a.db.WithContext(ctx).
		Preload("Org").
		Preload("App").
		Preload("Queue", app.DefaultQueueScope).
		Preload("Configs", func(db *gorm.DB) *gorm.DB {
			return db.Order("app_branch_configs_view_v1.created_at DESC").Limit(1)
		}).
		Preload("Configs.ConnectedGithubVCSConfig").
		Preload("Configs.PublicGitVCSConfig").
		Preload("Configs.InstallGroups", func(db *gorm.DB) *gorm.DB {
			return db.Order("app_branch_install_groups.order ASC")
		}).
		First(&branch, "id = ?", appBranchID)
	if res.Error != nil {
		if errors.Is(res.Error, gorm.ErrRecordNotFound) {
			var deleted app.AppBranch
			lookup := a.db.WithContext(ctx).Unscoped().Select("deleted_at").First(&deleted, "id = ?", appBranchID)
			if lookup.Error == nil && deleted.DeletedAt > 0 {
				return nil, temporal.NewNonRetryableApplicationError(
					fmt.Sprintf("app branch %s was deleted", appBranchID),
					"APP_BRANCH_DELETED",
					nil,
				)
			}
		}
		return nil, fmt.Errorf("unable to get app branch: %w", res.Error)
	}

	return &branch, nil
}

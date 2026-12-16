package activities

import (
	"context"
	"encoding/json"
	"fmt"

	"gorm.io/gorm"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/configdiff"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/driftresolution"
)

type UpdateInstallAppConfigIDInput struct {
	InstallID      string                     `json:"install_id" validate:"required"`
	NewAppConfigID string                     `json:"new_app_config_id" validate:"required"`
	VersionID      string                     `json:"version_id,omitempty"`
	Changes        app.InstallResourceChanges `json:"changes"`
}

// @temporal-gen-v2 activity
// @start-to-close-timeout 30s
func (a *Activities) UpdateInstallAppConfigID(ctx context.Context, input *UpdateInstallAppConfigIDInput) error {
	if input.InstallID == "" || input.NewAppConfigID == "" {
		return fmt.Errorf("install ID and app config ID are required")
	}
	var cfg app.AppConfig
	if err := a.db.WithContext(ctx).Where(app.AppConfig{ID: input.NewAppConfigID}).First(&cfg).Error; err != nil {
		return err
	}
	if cfg.BuildsPinned && !cfg.BuildsLocked {
		return fmt.Errorf("app config %s builds are not ready for rollout", cfg.ID)
	}
	return a.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		install, err := driftresolution.LockInstall(ctx, tx, input.InstallID)
		if err != nil {
			return err
		}
		if input.VersionID != "" && install.AppConfigID != input.NewAppConfigID {
			changes := input.Changes
			if changes.PreviousConfigID != install.AppConfigID {
				diff, err := configdiff.ComputeInstallConfigDiff(ctx, tx, install.AppConfigID, input.NewAppConfigID)
				if err != nil {
					return err
				}
				changes = diff.ResourceChanges(install.AppConfigID)
			}
			payload, err := json.Marshal(changes)
			if err != nil {
				return err
			}
			result := tx.Model(&app.InstallAppConfigVersion{}).
				Where(app.InstallAppConfigVersion{ID: input.VersionID, InstallID: input.InstallID, NewAppConfigID: input.NewAppConfigID}).
				Where("resource_changes IS NULL").
				UpdateColumn("resource_changes", gorm.Expr("?::jsonb || jsonb_build_object('advanced_at', (extract(epoch from clock_timestamp()) * 1000000)::bigint)", string(payload)))
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected == 0 {
				return fmt.Errorf("install update %s is missing or already processed", input.VersionID)
			}
		}
		if err := tx.Model(&app.Install{}).Where(app.Install{ID: input.InstallID}).
			Updates(map[string]interface{}{
				"app_config_id": input.NewAppConfigID,
				"app_config_ref": gorm.Expr(
					"COALESCE(NULLIF(app_config_ref, 'null'::jsonb), '{}'::jsonb) || jsonb_build_object('expected_config_id', ?::text)",
					input.NewAppConfigID,
				),
			}).Error; err != nil {
			return fmt.Errorf("unable to update install app_config_id: %w", err)
		}
		return nil
	})
}

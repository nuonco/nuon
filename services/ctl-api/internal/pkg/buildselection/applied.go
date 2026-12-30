package buildselection

import (
	"context"
	"errors"
	"fmt"

	"gorm.io/gorm"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
)

const sandboxKey = "sandbox"

// RedeployableBuildIDs keeps the applied builds that appConfigID still allows.
// Builds it drops should be replaced with the build selected by the config.
func RedeployableBuildIDs(ctx context.Context, db *gorm.DB, appConfigID string, applied map[string]string) (map[string]string, error) {
	allowed := make(map[string]string, len(applied))
	for key, buildID := range applied {
		if buildID == "" {
			continue
		}
		var err error
		if key == sandboxKey {
			err = validateAppliedSandbox(ctx, db, appConfigID, buildID)
		} else {
			err = validateAppliedComponent(ctx, db, appConfigID, key, buildID)
		}
		if errors.Is(err, ErrBuildNotAllowed) || errors.Is(err, gorm.ErrRecordNotFound) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("unable to check applied build %s: %w", buildID, err)
		}
		allowed[key] = buildID
	}
	return allowed, nil
}

func validateAppliedComponent(ctx context.Context, db *gorm.DB, appConfigID, componentID, buildID string) error {
	var build app.ComponentBuild
	if err := db.WithContext(ctx).Where(app.ComponentBuild{ID: buildID}).First(&build).Error; err != nil {
		return err
	}
	if build.Status != app.ComponentBuildStatusActive {
		return ErrBuildNotAllowed
	}
	return ValidateComponent(ctx, db, appConfigID, componentID, buildID)
}

func validateAppliedSandbox(ctx context.Context, db *gorm.DB, appConfigID, buildID string) error {
	var cfg app.AppConfig
	if err := db.WithContext(ctx).Where(app.AppConfig{ID: appConfigID}).First(&cfg).Error; err != nil {
		return err
	}
	var build app.AppSandboxBuild
	if err := db.WithContext(ctx).
		Preload("AppBranchRun").
		Where(app.AppSandboxBuild{ID: buildID, AppID: cfg.AppID}).
		First(&build).Error; err != nil {
		return err
	}
	if build.Status != app.AppSandboxBuildStatusActive {
		return ErrBuildNotAllowed
	}
	if !cfg.BuildsPinned || cfg.SandboxBuildID.String == buildID {
		return nil
	}
	if branchID := cfg.AppBranchID.String; branchID != "" && build.AppBranchRun != nil && build.AppBranchRun.AppBranchID == branchID {
		return nil
	}
	return ErrBuildNotAllowed
}

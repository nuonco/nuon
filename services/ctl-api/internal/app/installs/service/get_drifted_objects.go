package service

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/configdiff"
)

// @ID						GetDriftedObjects
// @Summary				get drifted objects for an install
// @Description.markdown	get_drifted_objects.md
// @Param					install_id	path	string	true	"install ID"
// @Tags					installs
// @Accept					json
// @Produce				json
// @Security				APIKey
// @Security				OrgID
// @Failure				400	{object}	stderr.ErrResponse
// @Failure				401	{object}	stderr.ErrResponse
// @Failure				403	{object}	stderr.ErrResponse
// @Failure				404	{object}	stderr.ErrResponse
// @Failure				500	{object}	stderr.ErrResponse
// @Success				200	{array}		app.DriftedObject
// @Router					/v1/installs/{install_id}/drifted-objects [get]
func (s *service) GetDriftedObjects(ctx *gin.Context) {
	org, err := cctx.OrgFromContext(ctx)
	if err != nil {
		ctx.Error(err)
		return
	}

	installID := ctx.Param("install_id")

	driftedObjects, err := s.findDriftedObjects(ctx, org.ID, installID)
	if err != nil {
		ctx.Error(fmt.Errorf("unable to get drifted objects for install %s: %w", installID, err))
		return
	}

	ctx.JSON(http.StatusOK, driftedObjects)
}

const driftedObjectFilter = "drift_check_id IS NOT NULL AND expected_state = 'ready' AND live_matches_expected IS NOT FALSE"

func (s *service) findDriftedObjects(ctx context.Context, orgID, installID string) ([]app.DriftedObject, error) {
	var driftedObjects []app.DriftedObject
	res := s.db.WithContext(ctx).
		Where(app.DriftedObject{OrgID: orgID, InstallID: installID}).
		Where(driftedObjectFilter).
		Order("resource_type, resource_name").
		Find(&driftedObjects)
	if res.Error != nil {
		return nil, fmt.Errorf("unable to get drifted objects: %w", res.Error)
	}

	filtered := driftedObjects[:0]
	for _, drift := range driftedObjects {
		if drift.ResourceType == app.DriftedObjectResourceTypeInstallSandbox {
			matches, err := s.sandboxDriftMatchesApplied(ctx, drift)
			if err != nil {
				return nil, fmt.Errorf("unable to check sandbox drift: %w", err)
			}
			if !matches {
				continue
			}
		}
		filtered = append(filtered, drift)
	}
	return filtered, nil
}

func (s *service) sandboxDriftMatchesApplied(ctx context.Context, drift app.DriftedObject) (bool, error) {
	var runs []app.InstallSandboxRun
	if err := s.db.WithContext(ctx).
		Preload("AppSandboxConfig", func(db *gorm.DB) *gorm.DB { return db.Unscoped() }).
		Preload("AppSandboxConfig.ConnectedGithubVCSConfig", func(db *gorm.DB) *gorm.DB { return db.Unscoped() }).
		Preload("AppSandboxConfig.PublicGitVCSConfig", func(db *gorm.DB) *gorm.DB { return db.Unscoped() }).
		Where("id IN ?", []string{drift.LiveID, drift.DriftCheckID}).
		Find(&runs).Error; err != nil {
		return false, err
	}
	var applied, scan *app.InstallSandboxRun
	for i := range runs {
		if runs[i].ID == drift.LiveID {
			applied = &runs[i]
		}
		if runs[i].ID == drift.DriftCheckID {
			scan = &runs[i]
		}
	}
	if applied == nil || scan == nil {
		return false, nil
	}
	if applied.AppSandboxConfigID == scan.AppSandboxConfigID {
		return true, nil
	}
	if applied.AppSandboxConfig.ID == "" || scan.AppSandboxConfig.ID == "" ||
		!configdiff.SandboxConfigsEqual(applied.AppSandboxConfig, scan.AppSandboxConfig) {
		return false, nil
	}
	next, err := configdiff.LatestActiveSandboxBuild(ctx, s.db, scan.AppSandboxConfig.AppConfigID)
	if err != nil {
		return false, err
	}
	if next == nil || drift.LiveArtifactID == "" {
		return false, nil
	}
	if next.ID == drift.LiveArtifactID {
		return true, nil
	}
	var live app.AppSandboxBuild
	if err := s.db.WithContext(ctx).Unscoped().
		Where(app.AppSandboxBuild{ID: drift.LiveArtifactID}).First(&live).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return false, nil
		}
		return false, err
	}
	return configdiff.SandboxSourcesEqual(&live, next), nil
}

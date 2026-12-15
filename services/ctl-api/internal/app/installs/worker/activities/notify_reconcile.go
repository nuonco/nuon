package activities

import (
	"context"

	"errors"

	"gorm.io/gorm"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/installs/helpers/syncstatus"
)

type NotifyReconcileTargetChangedRequest struct {
	VersionID string `json:"version_id,omitempty"`
	InstallID string `json:"install_id" validate:"required"`
	DriftKind string `json:"drift_kind"`
	FromStage int    `json:"from_stage"`
}

// @temporal-gen-v2 activity
// @by-field InstallID
func (a *Activities) NotifyReconcileTargetChanged(ctx context.Context, req NotifyReconcileTargetChangedRequest) error {
	svc, orgID, err := a.reconcileNotifier(ctx, req.InstallID)
	if svc == nil {
		return err
	}
	return svc.NotifyTargetChanged(ctx, orgID, req.InstallID, req.DriftKind, req.FromStage, app.ReconcileSource{Kind: "app-config-version", ID: req.VersionID})
}

type NotifyReconcileDriftDetectedRequest struct {
	WorkflowStepID string `json:"workflow_step_id,omitempty"`
	InstallID      string `json:"install_id" validate:"required"`
	OwnerID        string `json:"owner_id"`
	OwnerType      string `json:"owner_type"`
}

// @temporal-gen-v2 activity
// @by-field InstallID
func (a *Activities) NotifyReconcileDriftDetected(ctx context.Context, req NotifyReconcileDriftDetectedRequest) error {
	svc, orgID, err := a.reconcileNotifier(ctx, req.InstallID)
	if svc == nil {
		return err
	}
	return svc.NotifyDriftDetected(ctx, orgID, req.InstallID, req.OwnerID, req.OwnerType, req.WorkflowStepID)
}

func (a *Activities) reconcileNotifier(ctx context.Context, installID string) (*syncstatus.Helpers, string, error) {
	var install app.Install
	err := a.db.WithContext(ctx).Select("org_id").Where(app.Install{ID: installID}).First(&install).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, "", nil
	}
	if err != nil {
		return nil, "", err
	}
	return syncstatus.New(a.db, a.helpers, a.blobSvc, a.l), install.OrgID, nil
}

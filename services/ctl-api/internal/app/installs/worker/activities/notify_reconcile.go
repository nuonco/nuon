package activities

import (
	"context"

	"go.uber.org/zap"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/installs/helpers/syncstatus"
)

type NotifyReconcileTargetChangedRequest struct {
	InstallID string `json:"install_id" validate:"required"`
	DriftKind string `json:"drift_kind"`
	FromStage int    `json:"from_stage"`
}

// @temporal-gen-v2 activity
// @by-field InstallID
func (a *Activities) NotifyReconcileTargetChanged(ctx context.Context, req NotifyReconcileTargetChangedRequest) error {
	var install app.Install
	if err := a.db.WithContext(ctx).Select("id", "org_id").Where(app.Install{ID: req.InstallID}).First(&install).Error; err != nil {
		return nil
	}
	svc := syncstatus.New(a.db, a.helpers, a.blobSvc, a.l).WithCanceller(syncstatus.NewFlowCanceller(a.flowsClient))
	if err := svc.NotifyTargetChanged(ctx, install.OrgID, install.ID, req.DriftKind, req.FromStage); err != nil {
		a.l.Warn("unable to notify reconcile of target change",
			zap.String("install_id", req.InstallID), zap.String("drift_kind", req.DriftKind), zap.Error(err))
	}
	return nil
}

type NotifyReconcileDriftDetectedRequest struct {
	InstallID string `json:"install_id" validate:"required"`
	OwnerID   string `json:"owner_id"`
	OwnerType string `json:"owner_type"`
}

// @temporal-gen-v2 activity
// @by-field InstallID
func (a *Activities) NotifyReconcileDriftDetected(ctx context.Context, req NotifyReconcileDriftDetectedRequest) error {
	var install app.Install
	if err := a.db.WithContext(ctx).Select("id", "org_id").Where(app.Install{ID: req.InstallID}).First(&install).Error; err != nil {
		return nil
	}
	svc := syncstatus.New(a.db, a.helpers, a.blobSvc, a.l).WithCanceller(syncstatus.NewFlowCanceller(a.flowsClient))
	if err := svc.NotifyDriftDetected(ctx, install.OrgID, install.ID, req.OwnerID, req.OwnerType); err != nil {
		a.l.Warn("unable to notify reconcile of detected drift",
			zap.String("install_id", req.InstallID), zap.Error(err))
	}
	return nil
}

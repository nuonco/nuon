package activities

import (
	"context"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
)

type ReconcileInstallsInput struct {
	OrgID      string   `json:"org_id" validate:"required"`
	InstallIDs []string `json:"install_ids" validate:"required"`
}

// @temporal-gen-v2 activity
// @start-to-close-timeout 30s
func (a *Activities) ReconcileInstalls(ctx context.Context, input *ReconcileInstallsInput) (map[string]bool, error) {
	enabled, err := a.features.OrgHasFeature(ctx, input.OrgID, app.OrgFeatureReconcile)
	if err != nil || !enabled {
		return nil, err
	}
	var ids []string
	err = a.db.WithContext(ctx).Model(&app.Install{}).
		Where(app.Install{OrgID: input.OrgID}).
		Where("id IN ? AND reconcile_mode IN ?", input.InstallIDs, []app.InstallReconcileMode{app.InstallReconcileModeManual, app.InstallReconcileModeContinuous}).
		Pluck("id", &ids).Error
	if err != nil {
		return nil, err
	}
	installs := make(map[string]bool, len(ids))
	for _, id := range ids {
		installs[id] = true
	}
	return installs, nil
}

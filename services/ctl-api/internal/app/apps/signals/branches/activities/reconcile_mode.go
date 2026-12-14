package activities

import (
	"context"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
)

type IsInstallInReconcileModeInput struct {
	InstallID string `json:"install_id" validate:"required"`
}

type IsInstallInReconcileModeOutput struct {
	InReconcileMode bool                     `json:"in_reconcile_mode"`
	Mode            app.InstallReconcileMode `json:"mode"`
}

// @temporal-gen-v2 activity
// @start-to-close-timeout 30s
func (a *Activities) IsInstallInReconcileMode(ctx context.Context, input *IsInstallInReconcileModeInput) (*IsInstallInReconcileModeOutput, error) {
	mode, err := a.installHelpers.InstallReconcileMode(ctx, input.InstallID)
	if err != nil {
		return nil, err
	}
	return &IsInstallInReconcileModeOutput{
		InReconcileMode: mode != app.InstallReconcileModeOff,
		Mode:            mode,
	}, nil
}

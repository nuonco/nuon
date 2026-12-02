package activities

import (
	"context"

	"go.uber.org/zap"

	"github.com/nuonco/nuon/pkg/types/state"
)

type GetInstallStateRequest struct {
	InstallID                string `json:"install_id" validate:"required"`
	IncludeOutputSensitivity bool   `json:"include_output_sensitivity,omitempty"`
}

// @temporal-gen-v2 activity
// @by-field InstallID
// @start-to-close-timeout 5m
func (a *Activities) GetInstallState(ctx context.Context, req *GetInstallStateRequest) (*state.State, error) {
	st, err := a.helpers.GetInstallState(ctx, req.InstallID, false, false)
	if err != nil {
		return nil, err
	}
	if req.IncludeOutputSensitivity {
		if err := a.helpers.HydrateOutputSensitivity(ctx, st); err != nil {
			st.OutputSensitivity = nil
			a.l.Warn("unable to hydrate output sensitivity", zap.String("install_id", req.InstallID), zap.Error(err))
		}
	}
	return st, nil
}

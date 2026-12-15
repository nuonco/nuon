package activities

import (
	"context"

	"github.com/nuonco/nuon/pkg/types/state"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/inputstate"
)

type GetInstallStateRequest struct {
	InstallID         string `json:"install_id" validate:"required"`
	PinnedAppConfigID string `json:"pinned_app_config_id,omitempty"`
	PinnedInputsID    string `json:"pinned_inputs_id,omitempty"`
}

func PlanStateRequest(installID string, wf *app.Workflow) *GetInstallStateRequest {
	req := &GetInstallStateRequest{InstallID: installID}
	if wf != nil && wf.Request != nil && wf.Request.Reconcile != nil {
		req.PinnedAppConfigID = wf.Request.PinnedAppConfigID
		req.PinnedInputsID = wf.Request.Reconcile.InputsID
	}
	return req
}

// @temporal-gen-v2 activity
// @by-field InstallID
// @start-to-close-timeout 5m
func (a *Activities) GetInstallState(ctx context.Context, req *GetInstallStateRequest) (*state.State, error) {
	st, err := a.helpers.GetInstallState(ctx, req.InstallID, false, false)
	if err != nil || req.PinnedAppConfigID == "" {
		return st, err
	}
	if req.PinnedInputsID == "" {
		st.Inputs = state.NewInputsState()
		return st, nil
	}
	inputs, err := a.GetInstallInputsState(ctx, GetInstallInputsStateRequest{InstallID: req.InstallID, InputsID: req.PinnedInputsID})
	if err != nil {
		return nil, err
	}
	cfg, err := a.appsHelpers.GetFullAppConfig(ctx, req.PinnedAppConfigID, false)
	if err != nil {
		return nil, err
	}
	st.Inputs = inputstate.Resolve(inputs, cfg, false)
	return st, nil
}

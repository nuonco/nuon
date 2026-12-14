package activities

import (
	"context"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/generics"
)

type GetInstallInputsStateRequest struct {
	InstallID string `validate:"required"`
	InputsID  string
}

// @temporal-gen-v2 activity
// @by-field InstallID
func (a *Activities) GetInstallInputsState(ctx context.Context, req GetInstallInputsStateRequest) (*app.InstallInputs, error) {
	var inps app.InstallInputs
	q := a.db.WithContext(ctx).Where(app.InstallInputs{
		InstallID: req.InstallID,
	})
	if req.InputsID != "" {
		q = q.Where(app.InstallInputs{ID: req.InputsID})
	} else {
		q = q.Order("created_at desc")
	}
	res := q.First(&inps)
	if res.Error != nil {
		return nil, generics.TemporalGormError(res.Error, "unable to get install inputs")
	}

	return &inps, nil
}

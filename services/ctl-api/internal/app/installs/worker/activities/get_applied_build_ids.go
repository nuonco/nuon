package activities

import (
	"context"

	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/buildselection"
)

type GetRedeployableBuildIDsRequest struct {
	InstallID   string `validate:"required"`
	AppConfigID string `validate:"required"`
}

// @temporal-gen-v2 activity
func (a *Activities) GetRedeployableBuildIDs(ctx context.Context, req GetRedeployableBuildIDsRequest) (map[string]string, error) {
	applied, err := a.helpers.AppliedBuildIDs(ctx, req.InstallID)
	if err != nil {
		return nil, err
	}
	return buildselection.RedeployableBuildIDs(ctx, a.db, req.AppConfigID, applied)
}

package activities

import (
	"context"
)

type GetAppliedBuildIDsRequest struct {
	InstallID string `validate:"required"`
}

// @temporal-gen-v2 activity
func (a *Activities) GetAppliedBuildIDs(ctx context.Context, req GetAppliedBuildIDsRequest) (map[string]string, error) {
	return a.helpers.AppliedBuildIDs(ctx, req.InstallID)
}

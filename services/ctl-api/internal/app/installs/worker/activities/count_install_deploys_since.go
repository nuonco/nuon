package activities

import (
	"context"
	"fmt"
	"time"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
)

type CountInstallDeploysSinceRequest struct {
	InstallID string    `validate:"required"`
	Since     time.Time `validate:"required"`
}

type CountInstallDeploysSinceResponse struct {
	Count int64 `json:"count"`
}

// @temporal-gen-v2 activity
// @max-retries 3
func (a *Activities) CountInstallDeploysSince(ctx context.Context, req *CountInstallDeploysSinceRequest) (*CountInstallDeploysSinceResponse, error) {
	if req.InstallID == "" {
		return nil, fmt.Errorf("install id is required")
	}

	var count int64
	if err := a.db.WithContext(ctx).
		Model(&app.InstallDeploy{}).
		Where("install_component_id IN (?)", a.db.Model(&app.InstallComponent{}).
			Select("id").
			Where(app.InstallComponent{InstallID: req.InstallID})).
		Where("created_at >= ?", req.Since).
		Where(map[string]any{"plan_only": false}).
		Count(&count).Error; err != nil {
		return nil, fmt.Errorf("unable to count install deploys: %w", err)
	}
	return &CountInstallDeploysSinceResponse{Count: count}, nil
}

package activities

import (
	"context"
	"time"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/generics"
)

type ResetFlowFinishedAtRequest struct {
	ID string `validate:"required"`
}

// @temporal-gen-v2 activity
// @by-field ID
func (a *Activities) PkgWorkflowsFlowResetFlowFinishedAt(ctx context.Context, req ResetFlowFinishedAtRequest) error {
	return a.reopenFlow(ctx, req.ID)
}

func (a *Activities) reopenFlow(ctx context.Context, id string) error {
	var iwf app.Workflow
	if err := a.db.WithContext(ctx).Where("id = ?", id).Take(&iwf).Error; err != nil {
		return generics.TemporalGormError(err)
	}
	iwf.FinishedAt = time.Time{}
	if err := a.db.WithContext(ctx).Model(&iwf).Updates(map[string]any{"finished_at": nil, "name": iwf.ComputeName()}).Error; err != nil {
		return generics.TemporalGormError(err)
	}
	return nil
}

package activities

import (
	"context"
	"time"

	"github.com/pkg/errors"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/pkg/types/state"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx/keys"
)

type SaveStateRequest struct {
	State *state.State `validate:"required"`

	InstallID       string                         `validate:"required"`
	TriggeredByID   string                         `validate:"required"`
	TriggeredByType string                         `validate:"required"`
	GeneratedBy     app.InstallStateGenerateSource `validate:"required"`

	Scope *StatePublicationScope
}

// @temporal-gen-v2 activity
func (a *Activities) SaveState(ctx context.Context, req *SaveStateRequest) (result *app.InstallState, err error) {
	started := time.Now()
	defer func() { a.stateMetrics.Record(ctx, "save", started, err) }()
	// the blob upload in InstallState's BeforeCreate hook requires org_id on the context
	if keys.OrgIDFromContext(ctx) == "" {
		var install app.Install
		if res := a.db.WithContext(ctx).Select("org_id").First(&install, "id = ?", req.InstallID); res.Error != nil {
			return nil, errors.Wrap(res.Error, "unable to look up install org for state")
		}
		ctx = cctx.SetOrgIDContext(ctx, install.OrgID)
	}

	var published *app.InstallState
	if err := a.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		obj, err := a.publishState(ctx, tx, req)
		if err != nil {
			return err
		}
		published = obj
		return nil
	}); err != nil {
		return nil, err
	}
	return published, nil
}

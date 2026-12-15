package syncstatus

import (
	"context"

	"go.uber.org/fx"
	"go.uber.org/zap"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	installhelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/installs/helpers"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/blobstore"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/signal"
)

type FollowUpHookParams struct {
	fx.In

	DB       *gorm.DB                `name:"psql" optional:"true"`
	Installs *installhelpers.Helpers `optional:"true"`
	BlobSvc  blobstore.Service       `optional:"true"`
	L        *zap.Logger             `optional:"true"`
}

type FollowUpHook struct {
	helpers *Helpers
	l       *zap.Logger
}

func NewFollowUpHook(params FollowUpHookParams) *FollowUpHook {
	if params.DB == nil || params.Installs == nil || params.L == nil {
		return &FollowUpHook{}
	}
	return &FollowUpHook{helpers: New(params.DB, params.Installs, params.BlobSvc, params.L), l: params.L}
}

func (h *FollowUpHook) Name() string { return "reconcile-follow-up" }

func (h *FollowUpHook) Supports(event signal.SignalPhaseEvent) bool {
	return h.helpers != nil &&
		event.SignalType == "execute-workflow" &&
		event.WorkflowType == string(app.WorkflowTypeReconcile)
}

func (h *FollowUpHook) BeforePhase(context.Context, signal.SignalPhaseEvent) (signal.BeforePhaseDecision, error) {
	return signal.AllowPhaseDecision(), nil
}

func (h *FollowUpHook) AfterPhase(ctx context.Context, event signal.SignalPhaseEvent, _ signal.SignalPhaseOutcome) error {
	if event.Phase != signal.SignalPhaseExecute || event.WorkflowID == "" {
		return nil
	}
	if err := h.helpers.ReconcileFinished(ctx, event.WorkflowID); err != nil {
		h.l.Warn("unable to start reconcile follow-up",
			zap.String("workflow_id", event.WorkflowID), zap.Error(err))
		return h.helpers.db.WithContext(ctx).Model(&app.Workflow{}).Where(app.Workflow{ID: event.WorkflowID, Type: app.WorkflowTypeReconcile}).Update("metadata", gorm.Expr("coalesce(metadata, ''::hstore) || hstore(?, 'true')", handoffFailedKey)).Error
	}
	return nil
}

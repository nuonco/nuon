package activities

import (
	"context"

	"go.temporal.io/sdk/temporal"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/installs/helpers/syncstatus"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/installs/signals/reconcileinstall"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/callback"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/routing"
	flowclient "github.com/nuonco/nuon/services/ctl-api/internal/pkg/flow/client"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/flow/signals/executeflow"
)

func (a *Activities) WatchReconcileWorkflow(ctx context.Context, req reconcileinstall.WatchRequest) (bool, error) {
	ctx = routing.WithoutReplica(ctx)
	db := a.db.WithContext(ctx)
	qs, err := flowclient.FindQueueSignalByOwner(db, req.WorkflowID, executeflow.SignalType)
	if err != nil {
		return false, err
	}
	refs := callback.Refs{req.Callback}
	if err := db.Model(&app.QueueSignal{}).Where(app.QueueSignal{ID: qs.ID}).
		Where("NOT (coalesce(callbacks, '[]'::jsonb) @> ?::jsonb)", refs).
		UpdateColumn("callbacks", gorm.Expr("coalesce(callbacks, '[]'::jsonb) || ?::jsonb", refs)).Error; err != nil {
		return false, err
	}
	return a.handoffReady(ctx, req.InstallID, []string{req.WorkflowID})
}

func (a *Activities) handoffReady(ctx context.Context, installID string, ids []string) (bool, error) {
	var count int64
	err := a.db.WithContext(ctx).Model(&app.Workflow{}).
		Where(app.Workflow{OwnerID: installID, OwnerType: "installs"}).Where("id IN ?", ids).
		Where("finished_at IS NOT NULL OR status->>'status' IN ('cancelled','success') OR (type <> ? AND status->>'status' = 'error')", app.WorkflowTypeReconcile).
		Count(&count).Error
	return count == int64(len(ids)), err
}

func (a *Activities) FinishReconcileHandoff(ctx context.Context, sig reconcileinstall.Signal) error {
	ctx = routing.WithoutReplica(ctx)
	ready, err := a.handoffReady(ctx, sig.InstallID, sig.WorkflowIDs)
	if err != nil {
		return err
	}
	if !ready {
		return temporal.NewNonRetryableApplicationError("reconcile handoff still has unfinished workflows", "ReconcileHandoffIncomplete", nil, sig.InstallID)
	}
	svc := syncstatus.New(a.db, a.helpers, a.blobSvc, a.l)
	if sig.Draining {
		return svc.DeploymentsDrained(ctx, sig.InstallID)
	}
	return svc.ReconcileFinished(ctx, sig.WorkflowIDs[0])
}

func (a *Activities) MarkReconcileHandoffFailed(ctx context.Context, workflowID string) error {
	return syncstatus.New(a.db, a.helpers, a.blobSvc, a.l).MarkHandoffFailed(ctx, workflowID)
}

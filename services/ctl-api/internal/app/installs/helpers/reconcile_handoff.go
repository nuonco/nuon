package helpers

import (
	"context"
	"fmt"

	"gorm.io/gorm"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/installs/signals/reconcileinstall"
	queueclient "github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/client"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/queuenames"
)

func (h *Helpers) EnqueueReconcileHandoff(ctx context.Context, tx *gorm.DB, install *app.Install, workflows []app.Workflow) (func(), error) {
	spec, ok := queuenames.SpecByName(queuenames.OwnerInstalls, queuenames.InstallReconcileQueueName)
	if !ok {
		return nil, fmt.Errorf("install reconcile queue is not registered")
	}
	req := queueclient.CreateQueueRequest{
		OwnerID: install.ID, OwnerType: queuenames.OwnerInstalls, OrgID: &install.OrgID,
		Namespace: installsNamespace, Name: spec.Name, MaxInFlight: spec.MaxInFlight, MaxDepth: spec.MaxDepth,
	}
	q := req.Queue()
	if err := tx.Where(app.Queue{OwnerID: install.ID, OwnerType: req.OwnerType, Name: spec.Name}).FirstOrCreate(&q).Error; err != nil {
		return nil, err
	}
	sig := &reconcileinstall.Signal{InstallID: install.ID, Draining: workflows[0].Type != app.WorkflowTypeReconcile}
	for _, wf := range workflows {
		sig.WorkflowIDs = append(sig.WorkflowIDs, wf.ID)
	}
	resp, err := h.queueClient.EnqueueSignalInTransaction(ctx, tx, &queueclient.EnqueueSignalRequest{
		QueueID: q.ID, Signal: sig, OwnerID: install.ID, OwnerType: req.OwnerType,
	})
	if err != nil {
		return nil, err
	}
	return func() { queueclient.WakeSignal(h.queueClient, resp.ID) }, nil
}

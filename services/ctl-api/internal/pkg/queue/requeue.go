package queue

import (
	"sort"

	"github.com/pkg/errors"
	"go.temporal.io/sdk/workflow"
	"go.uber.org/zap"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/log"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/activities"
)

func (w *queue) requeueSignals(ctx workflow.Context) error {
	l, err := log.WorkflowLogger(ctx)
	if err != nil {
		return err
	}

	// fetching jobs from the queue in the DB
	l.Info("fetching previous signals from database and requeueing them")
	queueSignals, err := activities.AwaitGetQueueSignalsByQueueID(ctx, w.queueID)
	if err != nil {
		return errors.Wrap(err, "unable to get queue signals")
	}
	if w.recoverExecuting {
		sort.SliceStable(queueSignals, func(i, j int) bool {
			return queueSignals[i].Status.Status == app.StatusInProgress && queueSignals[j].Status.Status != app.StatusInProgress
		})
	}
	for _, queueSignal := range queueSignals {
		if w.inFlightSignals[queueSignal.ID] {
			l.Info("skipping already in-flight signal", zap.String("queue-signal-id", queueSignal.ID))
			continue
		}
		l.Info("requeuing signal", zap.String("queue-signal-id", queueSignal.ID), zap.Any("type", queueSignal.Type))
		w.inFlightSignals[queueSignal.ID] = true
		if !w.ch.SendAsync(QueueRef{
			WorkflowID: queueSignal.Workflow.ID,
			ID:         queueSignal.ID,
		}) {
			l.Warn("channel full during requeue, signal will be retried on next cycle",
				zap.String("queue-signal-id", queueSignal.ID))
			delete(w.inFlightSignals, queueSignal.ID)
		}
	}

	return nil
}

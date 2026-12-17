package queue

import (
	"time"

	"github.com/pkg/errors"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"
	"go.uber.org/zap"

	"github.com/nuonco/nuon/pkg/generics"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/callback"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/log"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/activities"
	handleractivities "github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/handler/activities"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/signal"
	statusactivities "github.com/nuonco/nuon/services/ctl-api/internal/pkg/workflows/status/activities"
)

// ErrSignalNoop is returned when a signal has already been processed (e.g. via direct-execute)
// and the dispatcher encounters it again. Callers should check for this error and skip gracefully.
var ErrSignalNoop = errors.New("queue signal already in terminal state")

func (q *queue) handleQueueSignal(ctx workflow.Context, queueRef QueueRef) error {
	l, err := log.WorkflowLogger(ctx)
	if err != nil {
		return err
	}

	l.Info("starting processing of queue signal")
	queueSignal, err := activities.LocalAwaitGetQueueSignalByQueueSignalID(ctx, queueRef.ID)
	if err != nil {
		return errors.Wrap(err, "unable to get queue signal")
	}

	// skip signals that were already processed (e.g. via direct-execute)
	if generics.SliceContains(queueSignal.Status.Status, []app.Status{app.StatusSuccess, app.StatusError, app.StatusCancelled}) {
		l.Info("queue signal already in terminal state, skipping",
			zap.String("queue-signal-id", queueSignal.ID),
			zap.String("status", string(queueSignal.Status.Status)))
		return ErrSignalNoop
	}

	// If the signal came from an emitter and emitter signals are globally disabled, noop it.
	if queueSignal.EmitterID != nil && q.cfg.DisableEmitterSignals {
		l.Info("emitter signals disabled globally, skipping",
			zap.String("queue-signal-id", queueSignal.ID),
			zap.String("queue-id", queueSignal.QueueID))
		_ = statusactivities.LocalAwaitUpdateQueueSignalStatusV2(ctx, statusactivities.UpdateQueueSignalStatusV2Request{
			QueueSignalID:     queueSignal.ID,
			Status:            app.StatusCancelled,
			StatusDescription: "emitter signals disabled",
		})
		return ErrSignalNoop
	}

	if queueSignal.ExecutionCount > 0 {
		l.Info("re-executing a signal that was already executed",
			zap.Any("status", queueSignal.Status),
			zap.String("queue-signal-id", queueSignal.ID),
			zap.String("status", string(queueSignal.Status.Status)))
	}

	var signalErr error
	var resumed bool
	if q.recoverExecuting && queueSignal.Status.Status == app.StatusInProgress {
		resumed, signalErr = awaitExecute(ctx, queueSignal.ID, queueSignal.Workflow.RunID, 0, true)
	}
	if !resumed {
		_ = statusactivities.LocalAwaitUpdateQueueSignalStatusV2(ctx, statusactivities.UpdateQueueSignalStatusV2Request{
			QueueSignalID: queueSignal.ID,
			Status:        app.StatusInProgress,
			Metadata: map[string]any{
				"dequeued_at": workflow.Now(ctx).UTC().Format(time.RFC3339),
			},
		})
		signalErr = q.processQueueSignal(ctx, l, queueSignal, queueRef)
	}
	if signalErr != nil {
		// Cancellation is a domain outcome, not a dispatch failure — the
		// cancel handler already persisted StatusCancelled; never stamp
		// error over it.
		if callback.IsCancelled(signalErr) {
			l.Info("queue signal was cancelled",
				zap.String("queue-signal-id", queueSignal.ID))
			return nil
		}

		// Persist error status so callers don't block forever — unless the
		// handler already finalised the signal (e.g. cancelled mid-execute):
		// the handler's status is the meaningful one and a blanket error
		// write would corrupt it.
		fresh, err := activities.LocalAwaitGetQueueSignalByQueueSignalID(ctx, queueRef.ID)
		shouldWriteError := err != nil || !generics.SliceContains(fresh.Status.Status, []app.Status{app.StatusSuccess, app.StatusError, app.StatusCancelled})
		if shouldWriteError {
			if statusErr := statusactivities.LocalAwaitUpdateQueueSignalStatusV2(ctx, statusactivities.UpdateQueueSignalStatusV2Request{
				QueueSignalID: queueSignal.ID,
				Status:        app.StatusError,
			}); statusErr != nil {
				l.Warn("failed to update queue signal status after error",
					zap.String("queue-signal-id", queueSignal.ID),
					zap.Error(statusErr))
			}
		}
		return signalErr
	}

	return nil
}

// processQueueSignal drives the handler through ready → validate → execute.
// Each update waits for accepted only (no heartbeating). The queue waits for a
// per-phase callback after validate and execute to guarantee ordering.
func (q *queue) processQueueSignal(ctx workflow.Context, l *zap.Logger, queueSignal *app.QueueSignal, queueRef QueueRef) error {
	// 1. Ready: start the handler workflow via update-with-start (waits for completed — fast).
	l.Info("starting handler workflow")
	readyResp, err := handleractivities.AwaitUpdateWorkflowReady(ctx, handleractivities.UpdateWorkflowReadyRequest{
		UpdateID:   queueSignal.ID,
		WorkflowID: queueRef.WorkflowID,
		QueueID:    queueSignal.QueueID,
	})
	if err != nil {
		return errors.Wrap(err, "unable to start handler")
	}

	// Persist the handler's RunID for recovery.
	err = activities.LocalAwaitUpdateQueueSignalRunID(ctx, &activities.UpdateQueueSignalRunIDRequest{
		QueueSignalID: queueSignal.ID,
		RunID:         readyResp.RunID,
	})
	if q.recoverExecuting && err != nil {
		return errors.Wrap(err, "unable to persist handler run ID")
	}

	// 2. Validate: send update (accepted-only), wait for callback.
	validateCB := callback.New(ctx, queueSignal.ID+"-validate")
	l.Info("sending validate update")
	if err := handleractivities.AwaitUpdateWorkflowValidate(ctx, handleractivities.UpdateWorkflowValidateRequest{
		UpdateID:   queueSignal.ID,
		WorkflowID: queueRef.WorkflowID,
		QueueID:    queueSignal.QueueID,
		RunID:      readyResp.RunID,
		Cb:         validateCB,
	}); err != nil {
		return errors.Wrap(err, "unable to send validate update")
	}

	if _, err := callback.AwaitWithTimeout(ctx, validateCB, callback.QuickTimeout); err != nil {
		return errors.Wrap(err, "validate failed")
	}

	// 3. Execute: send update (accepted-only), wait for callback.
	executeCB := callback.New(ctx, queueSignal.ID+"-execute")
	l.Info("sending execute update")
	if err := handleractivities.AwaitUpdateWorkflowExecute(ctx, handleractivities.UpdateWorkflowExecuteRequest{
		UpdateID:   queueSignal.ID,
		WorkflowID: queueRef.WorkflowID,
		QueueID:    queueSignal.QueueID,
		RunID:      readyResp.RunID,
		Cb:         executeCB,
	}); err != nil {
		return errors.Wrap(err, "unable to send execute update")
	}

	if q.recoverExecuting {
		_, err = awaitExecute(ctx, queueSignal.ID, readyResp.RunID, readyResp.ExecuteTimeout, false)
	} else {
		_, err = callback.AwaitWithTimeout(ctx, executeCB, signal.DeriveTimeout(queueSignal.Signal.Signal))
	}
	if err != nil {
		return errors.Wrap(err, "execute failed")
	}

	return nil
}

func awaitExecute(ctx workflow.Context, id, runID string, timeout time.Duration, recovering bool) (bool, error) {
	ref := callback.New(ctx, id+"-execute")
	var deadline time.Time
	if timeout > 0 {
		deadline = workflow.Now(ctx).Add(timeout)
	}
	interval := time.Minute
	if recovering {
		interval = 0
	}
	for {
		wait := interval
		if deadline.After(workflow.Now(ctx)) {
			wait = min(wait, deadline.Sub(workflow.Now(ctx)))
		}
		if wait > 0 {
			if _, err := callback.AwaitWithTimeout(ctx, ref, wait); !errors.Is(err, callback.ErrAwaitTimeout) {
				return true, err
			}
		}
		state, err := handleractivities.AwaitInspectExecute(ctx, handleractivities.InspectExecuteRequest{QueueSignalID: id, RunID: runID})
		if ctx.Err() != nil {
			return true, ctx.Err()
		}
		if err == nil {
			if state.Missing && recovering {
				return false, nil
			}
			recovering = false
			switch state.Status {
			case app.StatusSuccess:
				return true, nil
			case app.StatusCancelled:
				return true, temporal.NewNonRetryableApplicationError(state.Description, callback.CancelledErrType, nil)
			case app.StatusError:
				return true, errors.New(state.Description)
			}
			if deadline.IsZero() {
				deadline = state.Deadline
			}
			if !state.RunnerActive && !deadline.IsZero() && !workflow.Now(ctx).Before(deadline) {
				return true, callback.ErrAwaitTimeout
			}
		}
		interval = min(10*time.Minute, max(5*time.Second, interval*2))
	}
}

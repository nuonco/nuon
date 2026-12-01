package handler

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	enumsv1 "go.temporal.io/api/enums/v1"
	tclient "go.temporal.io/sdk/client"
	"go.temporal.io/sdk/temporal"

	temporalclient "github.com/nuonco/nuon/pkg/temporal/client"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/taskqueue"
)

const (
	updateWithStartMaxAttempts  = 15
	updateWithStartInitialDelay = 50 * time.Millisecond
	updateWithStartMaxDelay     = 5 * time.Second
	updateWithStartDeadlineGap  = time.Second
)

func RetryUpdate(ctx context.Context, updateName string, retryable func(error) bool, submit func(context.Context) error) error {
	delay := updateWithStartInitialDelay
	var lastErr error
	for attempt := 1; attempt <= updateWithStartMaxAttempts; attempt++ {
		attemptCtx, cancel := ctx, context.CancelFunc(func() {})
		if deadline, ok := ctx.Deadline(); ok {
			attemptCtx, cancel = context.WithDeadline(ctx, deadline.Add(-updateWithStartDeadlineGap))
		}
		err := submit(attemptCtx)
		cancel()
		if err == nil {
			return nil
		}
		if !retryable(err) {
			return err
		}
		lastErr = err
		if attempt == updateWithStartMaxAttempts {
			break
		}

		if deadline, ok := ctx.Deadline(); ok && time.Until(deadline) <= delay+updateWithStartDeadlineGap {
			return fmt.Errorf("%s handler not registered: %w: %w", updateName, context.DeadlineExceeded, lastErr)
		}

		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return fmt.Errorf("%s handler not registered: %w: %w", updateName, ctx.Err(), lastErr)
		case <-timer.C:
		}
		delay = min(delay*2, updateWithStartMaxDelay)
	}
	return fmt.Errorf("%s handler not registered after %d attempts: %w", updateName, updateWithStartMaxAttempts, lastErr)
}

func IsUnknownUpdate(err error, updateName string) bool {
	var appErr *temporal.ApplicationError
	return errors.As(err, &appErr) && strings.HasPrefix(appErr.Message(), "unknown update "+updateName+".")
}

// UpdateWithStartOptions configures the update sent to a handler workflow.
type UpdateWithStartOptions struct {
	UpdateName   string
	WaitForStage tclient.WorkflowUpdateStage
	Args         []any
}

// UpdateWithStart sends a Temporal update-with-start to the handler workflow
// for the given QueueSignal. Returns the WorkflowUpdateHandle for callers
// to retrieve results via handle.Get().
func UpdateWithStart(
	ctx context.Context,
	tc temporalclient.Client,
	qs *app.QueueSignal,
	opts UpdateWithStartOptions,
) (tclient.WorkflowUpdateHandle, error) {
	startOp := tc.NewWithStartWorkflowOperation(
		tclient.StartWorkflowOptions{
			ID:                       qs.Workflow.ID,
			TaskQueue:                handlerTaskQueue(qs),
			WorkflowIDConflictPolicy: enumsv1.WORKFLOW_ID_CONFLICT_POLICY_USE_EXISTING,
			RetryPolicy: &temporal.RetryPolicy{
				MaximumAttempts: 0,
			},
		},
		"Handler",
		HandlerRequest{
			QueueID:       qs.QueueID,
			QueueSignalID: qs.ID,
		},
	)
	return tc.UpdateWithStartWorkflowInNamespace(ctx, qs.Workflow.Namespace,
		tclient.UpdateWithStartWorkflowOptions{
			UpdateOptions: tclient.UpdateWorkflowOptions{
				WorkflowID:   qs.Workflow.ID,
				UpdateName:   opts.UpdateName,
				WaitForStage: opts.WaitForStage,
				Args:         opts.Args,
			},
			StartWorkflowOperation: startOp,
		})
}

// handlerTaskQueue returns the task queue a signal's handler must run on.
// Signals enqueued before task queue isolation have no task queue recorded, so
// it is derived from the namespace to land on a queue its workers poll.
func handlerTaskQueue(qs *app.QueueSignal) string {
	if qs.Workflow.TaskQueue != "" {
		return qs.Workflow.TaskQueue
	}
	return taskqueue.For(qs.Workflow.Namespace, qs.Queue.Name)
}

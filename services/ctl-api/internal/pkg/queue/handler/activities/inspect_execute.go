package activities

import (
	"context"
	"errors"
	"slices"
	"time"

	commonpb "go.temporal.io/api/common/v1"
	enumspb "go.temporal.io/api/enums/v1"
	"go.temporal.io/api/serviceerror"
	updatepb "go.temporal.io/api/update/v1"
	"go.temporal.io/api/workflowservice/v1"
	"go.temporal.io/sdk/activity"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/pkg/metrics"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/callback"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/generics"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/queuecctx"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/signal"
	statusactivities "github.com/nuonco/nuon/services/ctl-api/internal/pkg/workflows/status/activities"
)

type ExecuteState struct {
	Status       app.Status
	Description  string
	Deadline     time.Time
	Missing      bool
	RunnerActive bool
}

// @temporal-gen-v2 activity
// @start-to-close-timeout 5s
// @max-retries 1
// @as-wrapper
// @wrapper-prefix HandlerInternal
func (a *Activities) inspectExecute(ctx context.Context, queueSignalID, runID string) (*ExecuteState, error) {
	db := a.db.WithContext(ctx)
	var qs app.QueueSignal
	err := db.Where(app.QueueSignal{ID: queueSignalID}).First(&qs).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return &ExecuteState{Status: app.StatusCancelled, Description: "queue signal deleted"}, nil
	}
	if err != nil {
		return nil, err
	}
	state := &ExecuteState{Status: qs.Status.Status, Description: qs.Status.StatusHumanDescription}
	switch state.Status {
	case app.StatusSuccess, app.StatusError, app.StatusCancelled:
		return state, nil
	}
	if qs.Signal.Signal != nil {
		if timeout := signal.DeriveTimeout(qs.Signal.Signal); timeout > 0 {
			state.Deadline = executionStart(&qs).Add(timeout)
		}
	}
	if qs.SignalContext.AccountID == "" {
		qs.SignalContext.AccountID = qs.CreatedByID
	}
	ctx = queuecctx.Apply(ctx, qs.SignalContext)
	db = db.WithContext(ctx)
	if runID == "" {
		runID = qs.Workflow.RunID
	}
	ns := activity.GetInfo(ctx).WorkflowNamespace
	c, err := a.tclient.GetNamespaceClient(ns)
	if err != nil {
		return nil, err
	}
	resp, err := c.WorkflowService().PollWorkflowExecutionUpdate(ctx, &workflowservice.PollWorkflowExecutionUpdateRequest{
		Namespace: ns,
		UpdateRef: &updatepb.UpdateRef{
			WorkflowExecution: &commonpb.WorkflowExecution{WorkflowId: qs.Workflow.ID, RunId: runID},
			UpdateId:          qs.ID + "-execute",
		},
	})
	var missing *serviceerror.NotFound
	if errors.As(err, &missing) {
		if qs.ExecutionCount == 0 && qs.Status.Metadata["execute_started_at"] == nil {
			state.Missing = true
			return state, nil
		}
		run, describeErr := c.DescribeWorkflowExecution(ctx, qs.Workflow.ID, runID)
		if describeErr != nil && !errors.As(describeErr, &missing) {
			return nil, describeErr
		}
		if run.GetWorkflowExecutionInfo().GetStatus() == enumspb.WORKFLOW_EXECUTION_STATUS_RUNNING {
			err = nil
		}
	} else if err != nil {
		return nil, err
	}
	outcome := resp.GetOutcome()
	failure := outcome.GetFailure()
	interrupted := err != nil || failure.GetApplicationFailureInfo().GetType() == "AcceptedUpdateCompletedWorkflow"
	if qs.OwnerType == "runner_jobs" && qs.OwnerID != "" && (interrupted || outcome == nil) {
		if !interrupted {
			state.RunnerActive = true
			return state, nil
		}
		active, err := a.reconcileInterruptedJob(ctx, db, qs.OwnerID)
		if err != nil {
			return nil, err
		}
		if active {
			state.RunnerActive = true
			return state, nil
		}
	}
	switch {
	case interrupted:
		state.Status, state.Description = app.StatusError, "handler closed before execution completed"
	case failure.GetCanceledFailureInfo() != nil:
		state.Status, state.Description = app.StatusCancelled, failure.GetMessage()
	case failure != nil:
		state.Status, state.Description = app.StatusError, failure.GetMessage()
	case outcome.GetSuccess() != nil:
		state.Status, state.Description = app.StatusSuccess, ""
	default:
		return state, nil
	}
	if interrupted {
		if err := a.sendInterruptedCallbacks(ctx, &qs, state.Description); err != nil {
			return nil, err
		}
	}
	status := app.NewCompositeStatus(ctx, state.Status)
	status.StatusHumanDescription = state.Description
	status.Metadata["execute_finished_at"] = time.Now().UTC().Format(time.RFC3339)
	status, err = statusactivities.NextCompositeStatus(ctx, qs.Status, status)
	if err != nil {
		return nil, err
	}
	res := generics.NewJSONBQuery(db).WhereJSON(generics.JSONBQuery{
		Operator: "=",
		Field:    "status",
		Path:     "status",
		Value:    string(app.StatusInProgress),
	}).Model(&qs).Update("status", status)
	if res.Error != nil {
		return nil, res.Error
	}
	if res.RowsAffected == 0 {
		return nil, errors.New("queue signal changed during recovery")
	}
	a.mw.Incr("queue.signal.processed", metrics.ToTags(map[string]string{
		"signal_type": string(qs.Type),
		"status":      string(state.Status),
	}))
	return state, nil
}

func (a *Activities) sendInterruptedCallbacks(ctx context.Context, qs *app.QueueSignal, desc string) error {
	if _, gated := qs.Signal.Signal.(signal.CompletionCallbacksWorkflow); gated {
		return nil
	}
	refs := qs.Callbacks
	if qs.Callback.IsSet() && !slices.Contains(refs, qs.Callback) {
		refs = append(refs, qs.Callback)
	}
	for _, ref := range refs {
		err := a.tclient.SignalWorkflowInNamespace(ctx, ref.Namespace, ref.WorkflowID, "", ref.SignalName,
			callback.Result{Status: string(app.StatusError), StatusDescription: desc})
		var missing *serviceerror.NotFound
		if err != nil && !errors.As(err, &missing) {
			return err
		}
	}
	return nil
}

func executionStart(qs *app.QueueSignal) time.Time {
	for _, key := range []string{"execute_started_at", "dequeued_at"} {
		stamp, _ := qs.Status.Metadata[key].(string)
		if t, err := time.Parse(time.RFC3339, stamp); err == nil {
			return t
		}
	}
	return qs.CreatedAt
}

func (a *Activities) reconcileInterruptedJob(ctx context.Context, db *gorm.DB, id string) (bool, error) {
	res := db.Model(&app.RunnerJob{}).Where(app.RunnerJob{ID: id, Status: app.RunnerJobStatusAvailable}).
		Updates(app.RunnerJob{Status: app.RunnerJobStatusNotAttempted, StatusDescription: "handler closed before pickup"})
	if res.Error != nil {
		return false, res.Error
	}
	if res.RowsAffected > 0 {
		if err := a.acctClient.DeleteRunnerJobCredentials(ctx, id); err != nil {
			return false, err
		}
	}
	var execution app.RunnerJobExecution
	err := db.Select("status").Where(app.RunnerJobExecution{RunnerJobID: id}).Order("created_at DESC").Take(&execution).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, nil
	}
	return execution.Status.IsRunning(), err
}

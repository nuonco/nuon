package executeflow

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/nuonco/nuon/pkg/temporal/dataconverter"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/converter"
	"go.temporal.io/sdk/testsuite"
	"go.temporal.io/sdk/workflow"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/callback"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/flow/directive"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/client"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/handler"
	signaldb "github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/signal/db"
	sharedactivities "github.com/nuonco/nuon/services/ctl-api/internal/pkg/workflows/activities"
	statusactivities "github.com/nuonco/nuon/services/ctl-api/internal/pkg/workflows/status/activities"
	workflowactivities "github.com/nuonco/nuon/services/ctl-api/internal/pkg/workflows/workflow/activities"
)

func TestDependencyCancellationIncludesLateEnqueues(t *testing.T) {
	for name, tc := range map[string]struct{ late bool }{"all active": {}, "enqueue completes after cancel": {late: true}} {
		t.Run(name, func(t *testing.T) {
			var suite testsuite.WorkflowTestSuite
			env := suite.NewTestWorkflowEnvironment()
			env.SetDataConverter(converter.NewCompositeDataConverter(
				signaldb.NewPayloadConverter(), converter.NewNilPayloadConverter(),
				converter.NewByteSlicePayloadConverter(), dataconverter.NewJSONConverter(),
			))
			groups := []app.WorkflowStepGroup{{ID: "a", GroupIdx: 1, DependsOn: []int{}}, {ID: "b", GroupIdx: 2, DependsOn: []int{}}, {ID: "c", GroupIdx: 3, DependsOn: []int{}}}
			steps := make([]app.WorkflowStep, len(groups))
			for i, group := range groups {
				steps[i] = app.WorkflowStep{ID: group.ID + "-step", WorkflowStepGroupID: group.ID, Status: app.CompositeStatus{Status: app.StatusPending}}
			}
			acts := &workflowactivities.Activities{}
			shared := &sharedactivities.Activities{}
			queue := &client.Client{}
			env.OnActivity(acts.PkgWorkflowsFlowGetFlowSteps, mock.Anything, mock.Anything).Return(steps, nil)
			var mu sync.Mutex
			refs := make(map[string]callback.Ref)
			var cancelled, started []string
			for _, id := range []string{"a", "b"} {
				m := env.OnActivity(shared.EnqueueSignalToOwner, mock.Anything,
					mock.MatchedBy(func(req *sharedactivities.EnqueueSignalToOwnerRequest) bool { return req.SignalOwnerID == id })).
					Return(func(_ context.Context, req *sharedactivities.EnqueueSignalToOwnerRequest) (*sharedactivities.EnqueueSignalToOwnerResponse, error) {
						mu.Lock()
						defer mu.Unlock()
						started = append(started, id)
						refs["signal-"+id] = req.Callback
						return &sharedactivities.EnqueueSignalToOwnerResponse{QueueSignalID: "signal-" + id}, nil
					}).Once()
				if id == "b" && tc.late {
					m.After(2 * time.Second)
				}
			}
			env.OnActivity(queue.CancelSignal, mock.Anything, mock.Anything).Return(func(_ context.Context, id string) (*handler.CancelResponse, error) {
				mu.Lock()
				defer mu.Unlock()
				cancelled = append(cancelled, id)
				env.SignalWorkflow(refs[id].SignalName, callback.Result{Status: "cancelled"})
				return &handler.CancelResponse{}, nil
			})
			env.ExecuteWorkflow(func(ctx workflow.Context) (directive.Group, error) {
				s := &Signal{WorkflowID: "flow", Resident: true}
				workflow.Go(ctx, func(gCtx workflow.Context) {
					count := 2
					if tc.late {
						count = 1
					}
					if err := workflow.Await(gCtx, func() bool { return len(s.activeComponentGroups) >= count }); err != nil {
						return
					}
					s.intent = cancelIntent
					s.cancelActiveGroups(gCtx)
				})
				result := s.executeDependencies(ctx, groups, &app.Workflow{ID: "flow"})
				if err := workflow.Await(ctx, func() bool { return len(s.activeComponentGroups) == 0 }); err != nil {
					return "", err
				}
				return result.Directive, result.Err
			})
			require.NoError(t, env.GetWorkflowError())
			var d directive.Group
			require.NoError(t, env.GetWorkflowResult(&d))
			require.Equal(t, directive.GroupStop, d)
			require.ElementsMatch(t, []string{"a", "b"}, started)
			require.ElementsMatch(t, []string{"signal-a", "signal-b"}, cancelled)
			env.AssertExpectations(t)
		})
	}
}

func TestDependencyCancellationSettlesParkedSiblings(t *testing.T) {
	for name, tc := range map[string]struct{ legacy bool }{"parked approval and retry": {}, "legacy history": {legacy: true}} {
		t.Run(name, func(t *testing.T) {
			var suite testsuite.WorkflowTestSuite
			env := suite.NewTestWorkflowEnvironment()
			env.SetDataConverter(dataconverter.NewJSONConverter())
			steps := []app.WorkflowStep{
				{ID: "done", GroupIdx: 0, WorkflowStepGroupID: "done", Status: app.CompositeStatus{Status: app.StatusSuccess}},
				{ID: "approval", GroupIdx: 1, WorkflowStepGroupID: "a", Status: app.CompositeStatus{Status: app.AwaitingApproval}},
				{ID: "retry", GroupIdx: 2, WorkflowStepGroupID: "b", Status: app.CompositeStatus{Status: app.StatusError}, ResultDirective: string(directive.StepAwaitRetry)},
				{ID: "dependent", GroupIdx: 3, WorkflowStepGroupID: "c", Status: app.CompositeStatus{Status: app.StatusPending}},
			}
			groups := []app.WorkflowStepGroup{
				{ID: "done", GroupIdx: 0, Status: app.CompositeStatus{Status: app.StatusSuccess}},
				{ID: "a", GroupIdx: 1, DependsOn: []int{}},
				{ID: "b", GroupIdx: 2, DependsOn: []int{}},
				{ID: "c", GroupIdx: 3, DependsOn: []int{1, 2}},
			}
			var mu sync.Mutex
			var targets []string
			statuses := make(map[string]app.Status)
			if tc.legacy {
				env.OnGetVersion("component-wave-cancellation-v1", workflow.DefaultVersion, 1).Return(workflow.DefaultVersion)
			} else {
				acts := &workflowactivities.Activities{}
				status := &statusactivities.Activities{}
				env.OnActivity(acts.PkgWorkflowsFlowUpdateFlowFinishedAt, mock.Anything, mock.Anything).Return(nil)
				env.OnActivity(status.PkgStatusUpdateFlowStatus, mock.Anything, mock.Anything).Return(nil)
				env.OnActivity(acts.PkgWorkflowsFlowGetFlowStepGroups, mock.Anything, "flow").Return(groups, nil)
				env.OnActivity(acts.PkgWorkflowsFlowGetFlowSteps, mock.Anything, mock.Anything).Return(steps, nil)
				env.OnActivity(acts.ForwardCancelStepToGroup, mock.Anything, mock.Anything).Return(false, nil)
				env.OnActivity(acts.PkgWorkflowsFlowUpdateFlowStepResultDirective, mock.Anything, mock.Anything).Return(nil)
				env.OnActivity(acts.PkgWorkflowsFlowUpdateFlowStepGroupResultDirective, mock.Anything, mock.Anything).Return(nil)
				env.OnActivity(acts.PkgWorkflowsFlowUpdateFlowStepTargetStatus, mock.Anything, mock.Anything).Return(func(_ context.Context, req workflowactivities.UpdateFlowStepTargetStatusRequest) error {
					mu.Lock()
					defer mu.Unlock()
					targets = append(targets, req.StepID)
					return nil
				})
				env.OnActivity(status.PkgStatusUpdateFlowStepStatus, mock.Anything, mock.Anything).Return(func(_ context.Context, req statusactivities.UpdateStatusRequest) error {
					mu.Lock()
					defer mu.Unlock()
					statuses[req.ID] = req.Status.Status
					return nil
				})
				env.OnActivity(status.PkgStatusUpdateFlowStepGroupStatus, mock.Anything, mock.Anything).Return(nil)
			}
			env.ExecuteWorkflow(func(ctx workflow.Context) (bool, error) {
				s := &Signal{WorkflowID: "flow", Resident: true}
				return s.cancelResidentDependencies(ctx)
			})
			require.NoError(t, env.GetWorkflowError())
			var handled bool
			require.NoError(t, env.GetWorkflowResult(&handled))
			require.Equal(t, !tc.legacy, handled)
			if !tc.legacy {
				require.Equal(t, []string{"approval", "retry"}, targets)
				require.Equal(t, app.StatusCancelled, statuses["approval"])
				require.Equal(t, app.StatusCancelled, statuses["retry"])
				require.Equal(t, app.StatusNotAttempted, statuses["dependent"])
				require.NotContains(t, statuses, "done")
			}
		})
	}
}

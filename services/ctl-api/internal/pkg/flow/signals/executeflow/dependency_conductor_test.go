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
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/flow"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/flow/directive"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/flow/signals/executeworkflowstepgroup"
	signaldb "github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/signal/db"
	sharedactivities "github.com/nuonco/nuon/services/ctl-api/internal/pkg/workflows/activities"
	statusactivities "github.com/nuonco/nuon/services/ctl-api/internal/pkg/workflows/status/activities"
	workflowactivities "github.com/nuonco/nuon/services/ctl-api/internal/pkg/workflows/workflow/activities"
)

func TestDependencyConductorJoin(t *testing.T) {
	for name, tc := range map[string]struct {
		d                   directive.Group
		resume, nonResident bool
	}{
		"both complete releases dependent":     {d: directive.GroupContinue},
		"approval blocks dependent":            {d: directive.GroupAwaitApproval},
		"failure blocks dependent":             {d: directive.GroupAwaitRetry},
		"nonresident failure blocks dependent": {d: directive.GroupAwaitRetry, nonResident: true},
		"resume keeps successful sibling":      {d: directive.GroupContinue, resume: true},
	} {
		t.Run(name, func(t *testing.T) {
			var suite testsuite.WorkflowTestSuite
			env := suite.NewTestWorkflowEnvironment()
			env.SetDataConverter(converter.NewCompositeDataConverter(
				signaldb.NewPayloadConverter(), converter.NewNilPayloadConverter(),
				converter.NewByteSlicePayloadConverter(), dataconverter.NewJSONConverter(),
			))
			groups := []app.WorkflowStepGroup{
				{ID: "a", GroupIdx: 1, DependsOn: []int{}},
				{ID: "b", GroupIdx: 2, DependsOn: []int{}},
				{ID: "c", GroupIdx: 3, DependsOn: []int{1, 2}},
			}
			steps := []app.WorkflowStep{
				{ID: "step-a", GroupIdx: 1, WorkflowStepGroupID: "a", Status: app.CompositeStatus{Status: app.StatusPending}},
				{ID: "step-b", GroupIdx: 2, WorkflowStepGroupID: "b", Status: app.CompositeStatus{Status: app.StatusPending}},
				{ID: "step-c", GroupIdx: 3, WorkflowStepGroupID: "c", Status: app.CompositeStatus{Status: app.StatusPending}},
			}
			if tc.resume {
				steps[0].Status.Status = app.StatusSuccess
				groups[0].Status.Status = app.StatusSuccess
			}
			flw := &app.Workflow{ID: "flow", OwnerType: "apps", Steps: steps}
			acts := &workflowactivities.Activities{}
			shared := &sharedactivities.Activities{}
			status := &statusactivities.Activities{}
			var mu sync.Mutex
			refs := make(map[string]callback.Ref)
			started := make([]string, 0)
			aDone, bDone := tc.resume, false
			env.OnActivity(acts.PkgWorkflowsFlowGetFlow, mock.Anything, workflowactivities.GetFlowRequest{ID: "flow"}).Return(flw, nil)
			env.OnActivity(acts.PkgWorkflowsFlowGetFlowStepGroups, mock.Anything, "flow").Return(groups, nil)
			env.OnActivity(acts.PkgWorkflowsFlowGetFlowSteps, mock.Anything, mock.Anything).Return(func(context.Context, workflowactivities.GetFlowStepsRequest) ([]app.WorkflowStep, error) {
				mu.Lock()
				defer mu.Unlock()
				return append([]app.WorkflowStep(nil), steps...), nil
			})
			env.OnActivity(acts.PkgWorkflowsFlowUpdateFlowStartedAt, mock.Anything, workflowactivities.UpdateFlowStartedAtRequest{ID: "flow"}).Return(nil)
			env.OnActivity(acts.PkgWorkflowsFlowUpdateFlowFinishedAt, mock.Anything, workflowactivities.UpdateFlowFinishedAtRequest{ID: "flow"}).Return(nil)
			env.OnActivity(status.PkgStatusUpdateFlowStatus, mock.Anything, mock.Anything).Return(nil)
			env.OnActivity(acts.PkgWorkflowsFlowGetFlowStepGroupByID, mock.Anything, mock.Anything).Return(func(_ context.Context, id string) (*app.WorkflowStepGroup, error) {
				d := directive.GroupContinue
				if id == "b" {
					d = tc.d
				}
				return &app.WorkflowStepGroup{ID: id, ResultDirective: string(d)}, nil
			})
			env.OnActivity(shared.EnqueueSignalToOwner, mock.Anything, mock.Anything).Return(func(_ context.Context, req *sharedactivities.EnqueueSignalToOwnerRequest) (*sharedactivities.EnqueueSignalToOwnerResponse, error) {
				mu.Lock()
				defer mu.Unlock()
				sig := req.Signal.(*executeworkflowstepgroup.Signal)
				require.False(t, sig.Parallel)
				if sig.StepGroupID == "c" {
					require.True(t, aDone && bDone, "dependent dispatched before both prerequisites finished")
					steps[2].Status.Status = app.StatusSuccess
					env.SignalWorkflow(req.Callback.SignalName, callback.Result{Status: "success"})
				}
				started = append(started, sig.StepGroupID)
				refs[sig.StepGroupID] = req.Callback
				return &sharedactivities.EnqueueSignalToOwnerResponse{QueueSignalID: "signal-" + sig.StepGroupID}, nil
			})
			env.RegisterDelayedCallback(func() {
				mu.Lock()
				defer mu.Unlock()
				if tc.resume {
					require.Equal(t, []string{"b"}, started)
				} else {
					require.ElementsMatch(t, []string{"a", "b"}, started, "both groups must dispatch before either completes")
					steps[0].Status.Status = app.StatusSuccess
					aDone = true
					env.SignalWorkflow(refs["a"].SignalName, callback.Result{Status: "success"})
				}
			}, time.Second)
			env.RegisterDelayedCallback(func() {
				mu.Lock()
				defer mu.Unlock()
				require.NotContains(t, started, "c")
				bDone = true
				steps[1].Status.Status = app.StatusSuccess
				env.SignalWorkflow(refs["b"].SignalName, callback.Result{Status: "success"})
			}, 2*time.Second)
			env.ExecuteWorkflow(func(ctx workflow.Context) (directive.Group, error) {
				s := &Signal{WorkflowID: "flow", Resident: !tc.nonResident, OwnerType: "apps"}
				start := 0
				if tc.resume {
					start = 1
				}
				err := s.handle(ctx, start)
				if len(s.activeComponentGroups) != 0 {
					return "", context.Canceled
				}
				switch err.(type) {
				case *flow.ApprovalPauseErr:
					return directive.GroupAwaitApproval, nil
				case *flow.AwaitRetryPauseErr:
					return directive.GroupAwaitRetry, nil
				}
				return directive.GroupContinue, err
			})
			require.NoError(t, env.GetWorkflowError())
			var result directive.Group
			require.NoError(t, env.GetWorkflowResult(&result))
			require.Equal(t, tc.d, result)
			if tc.d == directive.GroupContinue {
				require.Contains(t, started, "c")
			} else {
				require.NotContains(t, started, "c")
			}
		})
	}
}

func TestDependencyRetryLimitDoesNotPublishEmptyGroup(t *testing.T) {
	var suite testsuite.WorkflowTestSuite
	env := suite.NewTestWorkflowEnvironment()
	env.SetDataConverter(dataconverter.NewJSONConverter())
	acts := &workflowactivities.Activities{}
	env.OnActivity(acts.PkgWorkflowsFlowGetFlowSteps, mock.Anything, mock.Anything).Return([]app.WorkflowStep{
		{ID: "step", GroupIdx: 1, WorkflowStepGroupID: "group", GroupRetryIdx: 10},
	}, nil)
	env.OnActivity(acts.PkgWorkflowsFlowGetFlowStepGroupByID, mock.Anything, "group").Return(&app.WorkflowStepGroup{ID: "group", DependsOn: []int{}}, nil)
	env.ExecuteWorkflow(func(ctx workflow.Context) error {
		s := &Signal{WorkflowID: "flow"}
		return s.cloneGroupForRetry(ctx, 1)
	})
	require.ErrorContains(t, env.GetWorkflowError(), "group retry 11 exceeds max retries 10")
}

func TestDependencyRetryPreservesLatestGroupMetadata(t *testing.T) {
	for name, tc := range map[string]struct{ legacy bool }{"retry of retry": {}, "legacy history": {legacy: true}} {
		t.Run(name, func(t *testing.T) {
			var suite testsuite.WorkflowTestSuite
			env := suite.NewTestWorkflowEnvironment()
			env.SetDataConverter(dataconverter.NewJSONConverter())
			acts := &workflowactivities.Activities{}
			status := &statusactivities.Activities{}
			steps := []app.WorkflowStep{
				{ID: "old", Name: "old plan", GroupIdx: 1, WorkflowStepGroupID: "old-group", Retried: true},
				{ID: "latest", Name: "latest plan", GroupIdx: 1, WorkflowStepGroupID: "latest-group", GroupRetryIdx: 1},
				{ID: "sibling", Name: "sibling", GroupIdx: 2, WorkflowStepGroupID: "sibling-group"},
			}
			env.OnActivity(acts.PkgWorkflowsFlowGetFlowSteps, mock.Anything, mock.Anything).Return(steps, nil)
			if tc.legacy {
				env.OnGetVersion("preserve-retry-group-wave-v1", workflow.DefaultVersion, 1).Return(workflow.DefaultVersion)
			} else {
				env.OnActivity(acts.PkgWorkflowsFlowGetFlowStepGroupByID, mock.Anything, "latest-group").Return(&app.WorkflowStepGroup{ID: "latest-group", DependsOn: []int{0}}, nil).Once()
			}
			env.OnActivity(status.PkgStatusUpdateFlowStepGroupStatus, mock.Anything, mock.Anything).Return(nil)
			env.OnActivity(acts.PkgWorkflowsFlowUpdateFlowStepRetried, mock.Anything, mock.Anything).Return(nil)
			var groupReq workflowactivities.CreateFlowStepGroupsRequest
			var stepReq workflowactivities.CreateFlowStepsRequest
			env.OnActivity(acts.PkgWorkflowsFlowCreateFlowStepGroups, mock.Anything, mock.Anything).Return(func(_ context.Context, req workflowactivities.CreateFlowStepGroupsRequest) ([]*app.WorkflowStepGroup, error) {
				groupReq = req
				return []*app.WorkflowStepGroup{}, nil
			}).Once()
			env.OnActivity(acts.PkgWorkflowsFlowCreateFlowSteps, mock.Anything, mock.Anything).Return(func(_ context.Context, req workflowactivities.CreateFlowStepsRequest) ([]*app.WorkflowStep, error) {
				stepReq = req
				return []*app.WorkflowStep{}, nil
			}).Once()
			env.ExecuteWorkflow(func(ctx workflow.Context) error {
				s := &Signal{WorkflowID: "flow"}
				return s.cloneGroupForRetry(ctx, 1)
			})
			require.NoError(t, env.GetWorkflowError())
			require.Len(t, groupReq.Groups, 1)
			wantDeps := []int{0}
			if tc.legacy {
				wantDeps = nil
			}
			require.Equal(t, wantDeps, groupReq.Groups[0].DependsOn)
			require.False(t, groupReq.Groups[0].Parallel)
			require.Len(t, stepReq.Steps, 1)
			require.Equal(t, "latest plan", stepReq.Steps[0].Name)
			require.Equal(t, 2, stepReq.Steps[0].GroupRetryIdx)
			require.Equal(t, groupReq.Groups[0].ID, stepReq.Steps[0].WorkflowStepGroupID)
			env.AssertExpectations(t)
		})
	}
}

package testworker

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/interceptor"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/installs/signals/generateworkflowsteps"
	flowclient "github.com/nuonco/nuon/services/ctl-api/internal/pkg/flow/client"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/flow/directive"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/queuenames"
	signaldb "github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/signal/db"
	shared "github.com/nuonco/nuon/services/ctl-api/internal/pkg/workflows/activities"
	activities "github.com/nuonco/nuon/services/ctl-api/internal/pkg/workflows/workflow/activities"
)

type boundaryInterceptor struct {
	interceptor.WorkerInterceptorBase
}
type boundaryActivity struct {
	interceptor.ActivityInboundInterceptorBase
}

func newBoundaryInterceptor() interceptor.WorkerInterceptor { return &boundaryInterceptor{} }

func (*boundaryInterceptor) InterceptActivity(_ context.Context, next interceptor.ActivityInboundInterceptor) interceptor.ActivityInboundInterceptor {
	return &boundaryActivity{interceptor.ActivityInboundInterceptorBase{Next: next}}
}

var boundaryHooks sync.Map

func (a *boundaryActivity) ExecuteActivity(ctx context.Context, in *interceptor.ExecuteActivityInput) (any, error) {
	out, err := a.Next.ExecuteActivity(ctx, in)
	if err != nil || len(in.Args) != 1 {
		return out, err
	}
	var key string
	switch req := in.Args[0].(type) {
	case *shared.EnqueueSignalToOwnerRequest:
		if req.QueueName == queuenames.InstallWorkflowStepGroupsQueueName || req.QueueName == queuenames.InstallGenerateStepsQueueName {
			key = req.OwnerID
		}
	case activities.CheckFlowRunnerDisabledRequest:
		key = req.FlowID
	case activities.GetFlowRequest:
		if flw, ok := out.(*app.Workflow); ok && len(flw.Steps) > 0 && flw.Steps[0].ResultDirective == string(directive.StepRetry) {
			key = req.ID + "/retry"
		}
	}
	if key != "" {
		if hook, ok := boundaryHooks.LoadAndDelete(key); ok {
			if err := hook.(func(context.Context) error)(ctx); err != nil {
				return nil, err
			}
		}
	}
	return out, nil
}

func (e *FlowTestSuite) holdBoundary(key string) (wait, release func()) {
	entered, resume := make(chan struct{}), make(chan struct{})
	release = sync.OnceFunc(func() { close(resume) })
	e.T().Cleanup(release)
	e.T().Cleanup(func() { boundaryHooks.Delete(key) })
	boundaryHooks.Store(key, func(ctx context.Context) error {
		close(entered)
		select {
		case <-resume:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	})
	return func() {
		select {
		case <-entered:
		case <-time.After(20 * time.Second):
			e.T().Fatal("activity boundary not reached")
		}
	}, release
}

func boundarySteps(n, delayed int) []app.WorkflowStep {
	steps := make([]app.WorkflowStep, n)
	for i := range steps {
		group := i + 1
		steps[i] = app.WorkflowStep{Name: fmt.Sprintf("group-%d", group), Idx: group * 100, GroupIdx: group,
			ExecutionType: app.WorkflowStepExecutionTypeSystem, Status: app.CompositeStatus{Status: app.StatusPending},
			QueueSignal: &signaldb.SignalData{Signal: &SuccessSignal{}}}
		if group == delayed {
			steps[i].QueueSignal.Signal = &DelaySignal{Duration: 3 * time.Second}
		}
	}
	return steps
}

func (e *FlowTestSuite) TestGracefulCancelDuringDispatch() {
	ctx := e.service.Seed.EnsureAccount(e.T().Context(), e.T())
	ctx = e.service.Seed.EnsureOrg(ctx, e.T())
	id, typ := newTestOwner()
	f, q := e.setupFlowTest(ctx, id, typ, boundarySteps(2, 1))
	wait, release := e.holdBoundary(id)
	e.enqueueFlow(ctx, q, f, id, typ)
	wait()
	e.waitForStepInProgress(ctx, f.ID, "group-1")
	resp, err := e.service.FlowClient.GracefulCancelWorkflow(ctx, &flowclient.GracefulCancelWorkflowRequest{InstallWorkflowID: f.ID})
	release()
	require.NoError(e.T(), err)
	require.True(e.T(), resp.Draining)
	e.waitForWorkflowStatus(ctx, f.ID, app.StatusCancelled)
	require.Equal(e.T(), app.StatusSuccess, e.stepByName(ctx, f.ID, "group-1").Status.Status)
	require.Equal(e.T(), app.StatusNotAttempted, e.stepByName(ctx, f.ID, "group-2").Status.Status)
	e.assertTemporalDrained(ctx, f.ID)
}

func (e *FlowTestSuite) TestPauseDuringPreparation() {
	for _, phase := range []string{"generation", "runner check"} {
		e.T().Run(phase, func(t *testing.T) {
			e := &FlowTestSuite{t: t, service: e.service, queueCache: map[string]*app.Queue{}}
			ctx := e.service.Seed.EnsureAccount(t.Context(), t)
			ctx = e.service.Seed.EnsureOrg(ctx, t)
			id, typ := newTestOwner()
			var f *app.Workflow
			var q, key string
			if phase == "generation" {
				const kind app.WorkflowType = "test_pause_generation"
				registerTestGenerator(typ, kind, func(workflow.Context, *app.Workflow) (*app.GenerateStepsResult, error) {
					steps := boundarySteps(2, 0)
					return &app.GenerateStepsResult{Groups: []*app.WorkflowStepGroup{
						{GroupIdx: 1, EagerExecution: true, Status: steps[0].Status}, {GroupIdx: 2, Status: steps[1].Status}},
						Steps: []*app.WorkflowStep{&steps[0], &steps[1]}}, nil
				})
				for _, name := range []string{queuenames.InstallWorkflowStepGroupsQueueName, queuenames.InstallSignalsQueueName, queuenames.InstallGenerateStepsQueueName, queuenames.InstallWorkflowStepsQueueName} {
					e.createTestQueue(ctx, id, typ, name)
				}
				q = e.createTestQueue(ctx, id, typ, "install-workflows").ID
				f = e.createTestWorkflow(ctx, id, typ, kind, &generateworkflowsteps.Signal{})
				key = id
			} else {
				typ = "installs"
				f, q = e.setupFlowTest(ctx, id, typ, boundarySteps(2, 0))
				key = f.ID
			}
			wait, release := e.holdBoundary(key)
			e.enqueueResidentFlow(ctx, q, f, id, typ, time.Second)
			wait()
			require.NoError(t, e.service.FlowClient.PauseWorkflow(ctx, &flowclient.PauseWorkflowRequest{InstallWorkflowID: f.ID}))
			release()
			e.assertTemporalDrained(ctx, f.ID)
			if phase == "generation" {
				require.Equal(t, true, e.getWorkflow(ctx, f.ID).Status.Metadata["all_steps_loaded"])
			}
			steps := e.getStepsByWorkflow(ctx, f.ID)
			require.Len(t, steps, 2)
			for _, step := range steps {
				require.Equal(t, app.StatusPending, step.Status.Status)
			}
			require.NoError(t, e.service.FlowClient.UnpauseWorkflow(ctx, &flowclient.UnpauseWorkflowRequest{InstallWorkflowID: f.ID}))
			e.waitForWorkflowStatus(ctx, f.ID, app.StatusSuccess)
			e.assertTemporalDrained(ctx, f.ID)
		})
	}
}

func (e *FlowTestSuite) TestGracefulCancelDrainLookupFailure() {
	ctx := e.service.Seed.EnsureAccount(e.T().Context(), e.T())
	ctx = e.service.Seed.EnsureOrg(ctx, e.T())
	id, typ := newTestOwner()
	steps := boundarySteps(1, 0)
	steps[0].QueueSignal.Signal = &AutoRetrySignal{}
	f, q := e.setupFlowTest(ctx, id, typ, steps)
	key := f.ID + "/retry"
	e.T().Cleanup(func() { boundaryHooks.Delete(key) })
	boundaryHooks.Store(key, func(context.Context) error {
		return temporal.NewNonRetryableApplicationError("drain lookup failed", "test", nil)
	})
	e.enqueueResidentFlow(ctx, q, f, id, typ, time.Second)
	e.waitForStepStatus(ctx, e.getStepsByWorkflow(ctx, f.ID)[0].ID, app.StatusError)
	e.assertTemporalDrained(ctx, f.ID)
	_, pending := boundaryHooks.Load(key)
	require.False(e.T(), pending)
	require.Len(e.T(), e.getStepsByWorkflow(ctx, f.ID), 1)
}

func (e *FlowTestSuite) TestPauseBeforeSixthGroup() {
	ctx := e.service.Seed.EnsureAccount(e.T().Context(), e.T())
	ctx = e.service.Seed.EnsureOrg(ctx, e.T())
	id, typ := newTestOwner()
	f, q := e.setupFlowTest(ctx, id, typ, boundarySteps(6, 5))
	e.enqueueResidentFlow(ctx, q, f, id, typ, time.Second)
	e.waitForStepInProgress(ctx, f.ID, "group-5")
	require.NoError(e.T(), e.service.FlowClient.PauseWorkflow(ctx, &flowclient.PauseWorkflowRequest{InstallWorkflowID: f.ID}))
	e.assertTemporalDrained(ctx, f.ID)
	require.Equal(e.T(), app.StatusSuccess, e.stepByName(ctx, f.ID, "group-5").Status.Status)
	require.Equal(e.T(), app.StatusPending, e.stepByName(ctx, f.ID, "group-6").Status.Status)
	require.NoError(e.T(), e.service.FlowClient.UnpauseWorkflow(ctx, &flowclient.UnpauseWorkflowRequest{InstallWorkflowID: f.ID}))
	e.waitForWorkflowStatus(ctx, f.ID, app.StatusSuccess)
	require.Equal(e.T(), app.StatusSuccess, e.stepByName(ctx, f.ID, "group-6").Status.Status)
	e.assertTemporalDrained(ctx, f.ID)
}

func (e *FlowTestSuite) TestGracefulCancelBeforeSixthGroup() {
	ctx := e.service.Seed.EnsureAccount(e.T().Context(), e.T())
	ctx = e.service.Seed.EnsureOrg(ctx, e.T())
	id, typ := newTestOwner()
	f, q := e.setupFlowTest(ctx, id, typ, boundarySteps(6, 5))
	e.enqueueFlow(ctx, q, f, id, typ)
	e.waitForStepInProgress(ctx, f.ID, "group-5")
	resp, err := e.service.FlowClient.GracefulCancelWorkflow(ctx, &flowclient.GracefulCancelWorkflowRequest{InstallWorkflowID: f.ID})
	require.NoError(e.T(), err)
	require.True(e.T(), resp.Draining)
	e.waitForWorkflowStatus(ctx, f.ID, app.StatusCancelled)
	require.Equal(e.T(), app.StatusSuccess, e.stepByName(ctx, f.ID, "group-5").Status.Status)
	require.Equal(e.T(), app.StatusNotAttempted, e.stepByName(ctx, f.ID, "group-6").Status.Status)
	e.assertTemporalDrained(ctx, f.ID)
}

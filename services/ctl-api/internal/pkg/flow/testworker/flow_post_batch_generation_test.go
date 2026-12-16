package testworker

import (
	"fmt"
	"sync"

	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/workflow"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/installs/signals/generateworkflowsteps"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/queuenames"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/signal"
	signaldb "github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/signal/db"
)

var postBatchGenerators = struct {
	sync.Mutex
	once    sync.Once
	byOwner map[string]*postBatchGeneration
}{byOwner: map[string]*postBatchGeneration{}}

type postBatchGeneration struct {
	sync.Mutex
	seen [][]app.Status
	next func(*app.Workflow) (*app.GenerateStepsResult, error)
}

func (g *postBatchGeneration) generator(signals ...signal.Signal) func(*app.Workflow) (*app.GenerateStepsResult, error) {
	return func(flw *app.Workflow) (*app.GenerateStepsResult, error) {
		g.Lock()
		statuses := make([]app.Status, 0, len(flw.Steps))
		for _, step := range flw.Steps {
			statuses = append(statuses, step.Status.Status)
		}
		g.seen = append(g.seen, statuses)
		g.Unlock()

		next := len(flw.Steps)
		if next >= len(signals) {
			return &app.GenerateStepsResult{}, nil
		}
		groupIdx := next + 1
		return &app.GenerateStepsResult{
			Groups: []*app.WorkflowStepGroup{{GroupIdx: groupIdx, EagerExecution: next == 0, Status: app.CompositeStatus{Status: app.StatusPending}}},
			Steps: []*app.WorkflowStep{{
				Name:          fmt.Sprintf("resource-%d", groupIdx),
				GroupIdx:      groupIdx,
				ExecutionType: app.WorkflowStepExecutionTypeSystem,
				Status:        app.CompositeStatus{Status: app.StatusPending},
				QueueSignal:   &signaldb.SignalData{Signal: signals[next]},
			}},
		}, nil
	}
}

func (g *postBatchGeneration) calls() [][]app.Status {
	g.Lock()
	defer g.Unlock()
	return append([][]app.Status(nil), g.seen...)
}

func (e *FlowTestSuite) startPostBatchFlow(gen *postBatchGeneration, signals ...signal.Signal) *app.Workflow {
	ctx := e.service.Seed.EnsureAccount(e.T().Context(), e.T())
	ctx = e.service.Seed.EnsureOrg(ctx, e.T())
	ownerID, ownerType := newTestOwner()
	gen.next = gen.generator(signals...)
	postBatchGenerators.Lock()
	postBatchGenerators.byOwner[ownerID] = gen
	postBatchGenerators.Unlock()
	postBatchGenerators.once.Do(func() {
		registerTestGenerator(ownerType, app.WorkflowTypeReconcile, func(_ workflow.Context, flw *app.Workflow) (*app.GenerateStepsResult, error) {
			postBatchGenerators.Lock()
			owner := postBatchGenerators.byOwner[flw.OwnerID]
			postBatchGenerators.Unlock()
			if owner == nil {
				return nil, fmt.Errorf("no post-batch generator for owner %s", flw.OwnerID)
			}
			return owner.next(flw)
		})
	})

	workflowQueue := e.createTestQueue(ctx, ownerID, ownerType, "install-workflows")
	e.createTestQueue(ctx, ownerID, ownerType, queuenames.InstallWorkflowStepGroupsQueueName)
	e.createTestQueue(ctx, ownerID, ownerType, queuenames.InstallWorkflowStepsQueueName)
	e.createTestQueue(ctx, ownerID, ownerType, queuenames.InstallSignalsQueueName)
	e.createTestQueue(ctx, ownerID, ownerType, queuenames.InstallGenerateStepsQueueName)

	flw := e.createTestWorkflow(ctx, ownerID, ownerType, app.WorkflowTypeReconcile, &generateworkflowsteps.Signal{})
	e.enqueueFlow(ctx, workflowQueue.ID, flw, ownerID, ownerType)
	return flw
}

func (e *FlowTestSuite) TestPostBatchGenerationWaitsForPreviousGroup() {
	gen := &postBatchGeneration{}
	flw := e.startPostBatchFlow(gen, &SuccessSignal{}, &SuccessSignal{}, &SuccessSignal{})
	ctx := e.T().Context()

	e.waitForWorkflowStatus(ctx, flw.ID, app.StatusSuccess)

	steps := e.getStepsByWorkflow(ctx, flw.ID)
	require.Len(e.T(), steps, 3)
	for _, step := range steps {
		require.Equal(e.T(), app.StatusSuccess, step.Status.Status, step.Name)
	}

	var postBatchCalls [][]app.Status
	for _, call := range gen.calls() {
		if len(call) > 0 {
			postBatchCalls = append(postBatchCalls, call)
		}
	}
	require.Equal(e.T(), [][]app.Status{
		{app.StatusSuccess},
		{app.StatusSuccess, app.StatusSuccess},
		{app.StatusSuccess, app.StatusSuccess, app.StatusSuccess},
	}, postBatchCalls)
	e.assertTemporalDrained(ctx, flw.ID)
}

func (e *FlowTestSuite) TestPostBatchGenerationStopsAfterFailedGroup() {
	gen := &postBatchGeneration{}
	flw := e.startPostBatchFlow(gen, &SuccessSignal{}, &FailSignal{Reason: "apply failed"}, &SuccessSignal{})
	ctx := e.T().Context()

	e.waitForWorkflowStatus(ctx, flw.ID, app.StatusError)

	steps := e.getStepsByWorkflow(ctx, flw.ID)
	require.Len(e.T(), steps, 2)
	require.Equal(e.T(), app.StatusSuccess, steps[0].Status.Status)
	require.Equal(e.T(), app.StatusError, steps[1].Status.Status)
	for _, call := range gen.calls() {
		require.Less(e.T(), len(call), 2, "the generator ran after the failed group")
	}
	e.assertTemporalDrained(ctx, flw.ID)
}

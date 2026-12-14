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

var lazyGenerators = struct {
	sync.Mutex
	once    sync.Once
	byOwner map[string]*lazyGeneration
}{byOwner: map[string]*lazyGeneration{}}

type lazyGeneration struct {
	sync.Mutex
	seen [][]app.Status
	next func(*app.Workflow) (*app.GenerateStepsResult, error)
}

func (l *lazyGeneration) generator(signals ...signal.Signal) func(*app.Workflow) (*app.GenerateStepsResult, error) {
	return func(flw *app.Workflow) (*app.GenerateStepsResult, error) {
		l.Lock()
		statuses := make([]app.Status, 0, len(flw.Steps))
		for _, step := range flw.Steps {
			statuses = append(statuses, step.Status.Status)
		}
		l.seen = append(l.seen, statuses)
		l.Unlock()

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

func (l *lazyGeneration) calls() [][]app.Status {
	l.Lock()
	defer l.Unlock()
	return append([][]app.Status(nil), l.seen...)
}

func (e *FlowTestSuite) startLazyFlow(gen *lazyGeneration, signals ...signal.Signal) *app.Workflow {
	ctx := e.service.Seed.EnsureAccount(e.T().Context(), e.T())
	ctx = e.service.Seed.EnsureOrg(ctx, e.T())
	ownerID, ownerType := newTestOwner()
	gen.next = gen.generator(signals...)
	lazyGenerators.Lock()
	lazyGenerators.byOwner[ownerID] = gen
	lazyGenerators.Unlock()
	lazyGenerators.once.Do(func() {
		registerTestGenerator(ownerType, app.WorkflowTypeReconcile, func(_ workflow.Context, flw *app.Workflow) (*app.GenerateStepsResult, error) {
			lazyGenerators.Lock()
			owner := lazyGenerators.byOwner[flw.OwnerID]
			lazyGenerators.Unlock()
			if owner == nil {
				return nil, fmt.Errorf("no lazy generator for owner %s", flw.OwnerID)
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

func (e *FlowTestSuite) TestLazyGenerationGeneratesEachGroupAfterThePreviousFinishes() {
	gen := &lazyGeneration{}
	flw := e.startLazyFlow(gen, &SuccessSignal{}, &SuccessSignal{}, &SuccessSignal{})
	ctx := e.T().Context()

	e.waitForWorkflowStatus(ctx, flw.ID, app.StatusSuccess)

	steps := e.getStepsByWorkflow(ctx, flw.ID)
	require.Len(e.T(), steps, 3)
	for _, step := range steps {
		require.Equal(e.T(), app.StatusSuccess, step.Status.Status, step.Name)
	}

	var lazyCalls [][]app.Status
	for _, call := range gen.calls() {
		if len(call) > 0 {
			lazyCalls = append(lazyCalls, call)
		}
	}
	require.Equal(e.T(), [][]app.Status{
		{app.StatusSuccess},
		{app.StatusSuccess, app.StatusSuccess},
		{app.StatusSuccess, app.StatusSuccess, app.StatusSuccess},
	}, lazyCalls)
	e.assertTemporalDrained(ctx, flw.ID)
}

func (e *FlowTestSuite) TestLazyGenerationStopsGeneratingAfterAFailedGroup() {
	gen := &lazyGeneration{}
	flw := e.startLazyFlow(gen, &SuccessSignal{}, &FailSignal{Reason: "apply failed"}, &SuccessSignal{})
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

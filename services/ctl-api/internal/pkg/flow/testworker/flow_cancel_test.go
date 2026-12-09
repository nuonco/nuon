package testworker

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/nuonco/nuon/pkg/shortid/domains"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	flowclient "github.com/nuonco/nuon/services/ctl-api/internal/pkg/flow/client"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/flow/directive"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/signal"
	signaldb "github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/signal/db"
)

// TestCancelStepCallsInnerCancel verifies that cancel-step propagates through
// all three tiers and invokes the inner signal's Cancel() method.
func (e *FlowTestSuite) TestCancelStepCallsInnerCancel() {
	ctx := e.service.Seed.EnsureAccount(e.T().Context(), e.T())
	ctx = e.service.Seed.EnsureOrg(ctx, e.T())
	ownerID, ownerType := newTestOwner()

	flw, queueID := e.setupFlowTest(ctx, ownerID, ownerType, []app.WorkflowStep{
		{Name: "cancellable-step", Idx: 100, GroupIdx: 1, ExecutionType: app.WorkflowStepExecutionTypeSystem,
			QueueSignal: &signaldb.SignalData{Signal: &CancellableTestSignal{}}},
	})

	e.enqueueFlow(ctx, queueID, flw, ownerID, ownerType)

	// Wait for the inner signal itself to be executing, not just the step: a
	// cancel that lands before the inner handler accepts updates falls back to
	// a direct DB status write and never invokes Cancel().
	stepID := e.waitForStepInProgress(ctx, flw.ID, "cancellable-step")
	require.Eventually(e.T(), func() bool {
		var qs app.QueueSignal
		err := e.service.DB.WithContext(ctx).
			Where(app.QueueSignal{OwnerID: stepID, OwnerType: "install_workflow_steps", Type: CancellableTestSignalType}).
			First(&qs).Error
		_, started := qs.Status.Metadata["execute_started_at"]
		return err == nil && qs.Status.Status == app.StatusInProgress && started
	}, pollTimeout, pollInterval, "inner signal should be executing before cancellation")
	innerSignal := e.getLatestQueueSignal(ctx, stepID, "install_workflow_steps", CancellableTestSignalType)

	// Cancel the step via the flow client
	_, err := e.service.FlowClient.CancelStep(ctx, &flowclient.CancelStepRequest{
		InstallWorkflowID: flw.ID,
		StepID:            stepID,
	})
	require.Nil(e.T(), err)

	require.Eventually(e.T(), func() bool {
		var qs app.QueueSignal
		err := e.service.DB.WithContext(ctx).
			Where(app.QueueSignal{ID: innerSignal.ID}).
			First(&qs).Error
		return err == nil && qs.Status.Status == app.StatusCancelled &&
			qs.Status.StatusHumanDescription == "cancel-callback-invoked"
	}, pollTimeout, pollInterval, "inner signal Cancel() should complete successfully")
	e.waitForWorkflowStatus(ctx, flw.ID, app.StatusCancelled)
	e.waitForStepStatus(ctx, stepID, app.StatusCancelled)
	e.assertTemporalDrained(ctx, flw.ID)
	require.Equal(e.T(), "stop", e.getStep(ctx, stepID).ResultDirective)
}

func (e *FlowTestSuite) TestCancelStepRetryWithoutTargetCancelsSupersededTarget() {
	ctx := e.service.Seed.EnsureAccount(e.T().Context(), e.T())
	ctx = e.service.Seed.EnsureOrg(ctx, e.T())
	flowID, deployID, clone := e.parkRetryWithoutTarget(ctx, false)
	require.Equal(e.T(), 1, clone.RetryIndex)

	e.cancelWorkflow(ctx, flowID)
	e.waitForWorkflowStatus(ctx, flowID, app.StatusCancelled)
	e.waitForDeployStatus(ctx, deployID, app.InstallDeployStatusCancelled)
}

func (e *FlowTestSuite) TestCancelGroupRetryWithoutTargetCancelsSupersededTarget() {
	ctx := e.service.Seed.EnsureAccount(e.T().Context(), e.T())
	ctx = e.service.Seed.EnsureOrg(ctx, e.T())
	flowID, deployID, clone := e.parkRetryWithoutTarget(ctx, true)
	require.Equal(e.T(), 0, clone.RetryIndex)
	require.Equal(e.T(), 1, clone.GroupRetryIdx)

	e.cancelWorkflow(ctx, flowID)
	e.waitForWorkflowStatus(ctx, flowID, app.StatusCancelled)
	e.waitForDeployStatus(ctx, deployID, app.InstallDeployStatusCancelled)
}

func (e *FlowTestSuite) TestSkipRetryWithoutTargetKeepsSupersededTarget() {
	ctx := e.service.Seed.EnsureAccount(e.T().Context(), e.T())
	ctx = e.service.Seed.EnsureOrg(ctx, e.T())
	flowID, deployID, clone := e.parkRetryWithoutTarget(ctx, false)

	_, err := e.service.FlowClient.SkipStep(ctx, &flowclient.SkipStepRequest{
		InstallWorkflowID: flowID,
		StepID:            clone.ID,
	})
	require.NoError(e.T(), err)
	e.waitForStepStatus(ctx, clone.ID, app.StatusUserSkipped)
	e.waitForWorkflowTerminal(ctx, flowID)
	require.Equal(e.T(), app.InstallDeployStatusRetried, e.getDeploy(ctx, deployID).Status)
}

func (e *FlowTestSuite) parkRetryWithoutTarget(ctx context.Context, group bool) (string, string, *app.WorkflowStep) {
	ownerID, ownerType := newTestOwner()
	deploy := e.seedDeployTarget(ctx, app.InstallDeployStatusError)
	stepID := domains.NewWorkflowStepID()
	var sig signal.Signal = &RetryWithoutTargetSignal{TargetStepID: stepID}
	if group {
		sig = &GroupRetryWithoutTargetSignal{RetryWithoutTargetSignal{TargetStepID: stepID}}
	}
	steps := []app.WorkflowStep{
		failingTargetedStep("retry-without-target", signaldb.SignalData{Signal: sig}, deploy),
	}
	steps[0].ID = stepID
	flw, queueID := e.setupLifecycleTest(ctx, ownerID, ownerType, steps)
	e.enqueueLifecycleFlow(ctx, queueID, flw, ownerID, ownerType)
	e.waitForWorkflowStatus(ctx, flw.ID, app.StatusFailedPendingRetry)

	_, err := e.service.FlowClient.RetryStep(ctx, &flowclient.RetryStepRequest{
		InstallWorkflowID: flw.ID,
		StepID:            steps[0].ID,
	})
	require.NoError(e.T(), err)

	var cloneID string
	require.Eventually(e.T(), func() bool {
		all, err := e.tryStepsByWorkflow(ctx, flw.ID)
		if err != nil {
			return false
		}
		for _, s := range all {
			if s.ID != steps[0].ID && s.Name == "retry-without-target" && s.Status.Status == app.StatusError {
				cloneID = s.ID
				return true
			}
		}
		return false
	}, pollTimeout, pollInterval, "retry clone did not fail")
	e.waitForWorkflowStatus(ctx, flw.ID, app.StatusFailedPendingRetry)

	clone := e.getStep(ctx, cloneID)
	require.Empty(e.T(), clone.StepTargetID)
	require.Equal(e.T(), app.InstallDeployStatusRetried, e.getDeploy(ctx, deploy.ID).Status)
	return flw.ID, deploy.ID, clone
}

func (e *FlowTestSuite) waitForDeployStatus(ctx context.Context, deployID string, want app.InstallDeployStatus) {
	require.Eventually(e.T(), func() bool {
		var got app.InstallDeploy
		err := e.service.DB.WithContext(ctx).First(&got, "id = ?", deployID).Error
		return err == nil && got.Status == want
	}, pollTimeout, pollInterval, "deploy did not reach status %s", want)
}

// TestCancelWorkflowPropagatesDown verifies that cancel-workflow stops the
// workflow and cancels in-flight steps.
func (e *FlowTestSuite) TestCancelWorkflowPropagatesDown() {
	ctx := e.service.Seed.EnsureAccount(e.T().Context(), e.T())
	ctx = e.service.Seed.EnsureOrg(ctx, e.T())
	ownerID, ownerType := newTestOwner()

	flw, queueID := e.setupFlowTest(ctx, ownerID, ownerType, []app.WorkflowStep{
		{Name: "cancellable-step", Idx: 100, GroupIdx: 1, ExecutionType: app.WorkflowStepExecutionTypeSystem,
			QueueSignal: &signaldb.SignalData{Signal: &CancellableTestSignal{}}},
		{Name: "after-cancel", Idx: 200, GroupIdx: 2, ExecutionType: app.WorkflowStepExecutionTypeSystem,
			QueueSignal: &signaldb.SignalData{Signal: &SuccessSignal{}}},
	})

	e.enqueueFlow(ctx, queueID, flw, ownerID, ownerType)

	// Wait for the first step to be in-progress
	e.waitForStepInProgress(ctx, flw.ID, "cancellable-step")

	// Cancel the entire workflow
	_, err := e.service.FlowClient.CancelWorkflow(ctx, &flowclient.CancelWorkflowRequest{
		InstallWorkflowID: flw.ID,
	})
	require.Nil(e.T(), err)

	// Wait for the workflow to reach a terminal state
	e.waitForWorkflowTerminal(ctx, flw.ID)

	// Verify step statuses
	steps := e.getStepsByWorkflow(ctx, flw.ID)
	for _, step := range steps {
		switch step.Name {
		case "cancellable-step":
			e.waitForStepStatus(ctx, step.ID, app.StatusCancelled)
		case "after-cancel":
			require.NotEqual(e.T(), app.StatusSuccess, step.Status.Status,
				"step after cancel should not have executed")
		}
	}
	e.assertTemporalDrained(ctx, flw.ID)
}

// TestCancelGroupPropagatesDown verifies that cancel-group cancels all steps
// in the specified group and stops the workflow.
func (e *FlowTestSuite) TestCancelGroupPropagatesDown() {
	ctx := e.service.Seed.EnsureAccount(e.T().Context(), e.T())
	ctx = e.service.Seed.EnsureOrg(ctx, e.T())
	ownerID, ownerType := newTestOwner()

	flw, queueID := e.setupFlowTest(ctx, ownerID, ownerType, []app.WorkflowStep{
		{Name: "cancellable-step", Idx: 100, GroupIdx: 1, ExecutionType: app.WorkflowStepExecutionTypeSystem,
			QueueSignal: &signaldb.SignalData{Signal: &CancellableTestSignal{}}},
		{Name: "g2-step", Idx: 200, GroupIdx: 2, ExecutionType: app.WorkflowStepExecutionTypeSystem,
			QueueSignal: &signaldb.SignalData{Signal: &SuccessSignal{}}},
	})

	e.enqueueFlow(ctx, queueID, flw, ownerID, ownerType)

	// Wait for the step to be in-progress
	stepID := e.waitForStepInProgress(ctx, flw.ID, "cancellable-step")

	// Cancel the group containing the step
	_, err := e.service.FlowClient.CancelGroup(ctx, &flowclient.CancelGroupRequest{
		InstallWorkflowID: flw.ID,
		StepID:            stepID,
	})
	require.Nil(e.T(), err)

	// Wait for the workflow to reach a terminal state
	e.waitForWorkflowTerminal(ctx, flw.ID)

	// Group 2 should not have executed
	steps := e.getStepsByWorkflow(ctx, flw.ID)
	for _, step := range steps {
		if step.Name == "g2-step" {
			require.NotEqual(e.T(), app.StatusSuccess, step.Status.Status,
				"group 2 should not have executed after group 1 cancellation")
		}
	}
	e.assertTemporalDrained(ctx, flw.ID)
}

func (e *FlowTestSuite) stepByName(ctx context.Context, workflowID, name string) app.WorkflowStep {
	for _, s := range e.getStepsByWorkflow(ctx, workflowID) {
		if s.Name == name {
			return s
		}
	}
	require.FailNow(e.T(), "step not found", name)
	return app.WorkflowStep{}
}

func (e *FlowTestSuite) TestGracefulCancelDrainsActiveGroup() {
	ctx := e.service.Seed.EnsureAccount(e.T().Context(), e.T())
	ctx = e.service.Seed.EnsureOrg(ctx, e.T())
	ownerID, ownerType := newTestOwner()

	flw, queueID := e.setupFlowTest(ctx, ownerID, ownerType, []app.WorkflowStep{
		{Name: "pre-hook", Idx: 100, GroupIdx: 1, ExecutionType: app.WorkflowStepExecutionTypeSystem,
			QueueSignal: &signaldb.SignalData{Signal: &DelaySignal{Duration: 4 * time.Second}}},
		{Name: "plan", Idx: 110, GroupIdx: 1, ExecutionType: app.WorkflowStepExecutionTypeSystem,
			QueueSignal: &signaldb.SignalData{Signal: &SuccessSignal{}}},
		{Name: "apply", Idx: 120, GroupIdx: 1, ExecutionType: app.WorkflowStepExecutionTypeSystem,
			QueueSignal: &signaldb.SignalData{Signal: &SuccessSignal{}}},
		{Name: "post-hook", Idx: 130, GroupIdx: 1, ExecutionType: app.WorkflowStepExecutionTypeSystem,
			QueueSignal: &signaldb.SignalData{Signal: &SuccessSignal{}}},
		{Name: "g2-step", Idx: 200, GroupIdx: 2, ExecutionType: app.WorkflowStepExecutionTypeSystem,
			QueueSignal: &signaldb.SignalData{Signal: &SuccessSignal{}}},
	})
	e.enqueueFlow(ctx, queueID, flw, ownerID, ownerType)
	e.waitForStepInProgress(ctx, flw.ID, "pre-hook")

	resp, err := e.service.FlowClient.GracefulCancelWorkflow(ctx, &flowclient.GracefulCancelWorkflowRequest{
		InstallWorkflowID: flw.ID,
	})
	require.NoError(e.T(), err)
	require.True(e.T(), resp.Draining)
	require.Equal(e.T(), app.StatusInProgress, e.stepByName(ctx, flw.ID, "pre-hook").Status.Status)

	e.waitForWorkflowStatus(ctx, flw.ID, app.StatusCancelled)
	for _, name := range []string{"pre-hook", "plan", "apply", "post-hook"} {
		require.Equal(e.T(), app.StatusSuccess, e.stepByName(ctx, flw.ID, name).Status.Status, name)
	}
	require.Equal(e.T(), app.StatusNotAttempted, e.stepByName(ctx, flw.ID, "g2-step").Status.Status)
	require.False(e.T(), e.getWorkflow(ctx, flw.ID).FinishedAt.IsZero())
	e.assertTemporalDrained(ctx, flw.ID)
}

func (e *FlowTestSuite) TestGracefulCancelPreservesManualRetryFailureInActiveGroup() {
	ctx := e.service.Seed.EnsureAccount(e.T().Context(), e.T())
	ctx = e.service.Seed.EnsureOrg(ctx, e.T())
	ownerID, ownerType := newTestOwner()
	deploy := e.seedDeployTarget(ctx, app.InstallDeployStatusError)

	flw, queueID := e.setupFlowTest(ctx, ownerID, ownerType, []app.WorkflowStep{
		{Name: "pre-hook", Idx: 100, GroupIdx: 1, ExecutionType: app.WorkflowStepExecutionTypeSystem,
			QueueSignal: &signaldb.SignalData{Signal: &DelaySignal{Duration: 3 * time.Second}}},
		{Name: "apply", Idx: 110, GroupIdx: 1, ExecutionType: app.WorkflowStepExecutionTypeSystem,
			StepTargetID: deploy.ID, StepTargetType: "install_deploys",
			QueueSignal: &signaldb.SignalData{Signal: &ManualRetrySignal{}}},
		{Name: "post-hook", Idx: 120, GroupIdx: 1, ExecutionType: app.WorkflowStepExecutionTypeSystem,
			QueueSignal: &signaldb.SignalData{Signal: &SuccessSignal{}}},
		{Name: "g2-step", Idx: 200, GroupIdx: 2, ExecutionType: app.WorkflowStepExecutionTypeSystem,
			QueueSignal: &signaldb.SignalData{Signal: &SuccessSignal{}}},
	})
	e.enqueueFlow(ctx, queueID, flw, ownerID, ownerType)
	e.waitForStepInProgress(ctx, flw.ID, "pre-hook")

	resp, err := e.service.FlowClient.GracefulCancelWorkflow(ctx, &flowclient.GracefulCancelWorkflowRequest{
		InstallWorkflowID: flw.ID,
	})
	require.NoError(e.T(), err)
	require.True(e.T(), resp.Draining)

	e.waitForWorkflowStatus(ctx, flw.ID, app.StatusCancelled)
	require.Equal(e.T(), app.StatusSuccess, e.stepByName(ctx, flw.ID, "pre-hook").Status.Status)
	applyStep := e.stepByName(ctx, flw.ID, "apply")
	require.Equal(e.T(), app.StatusError, applyStep.Status.Status)
	require.Equal(e.T(), string(directive.StepStop), applyStep.ResultDirective)
	require.Equal(e.T(), app.InstallDeployStatusError, e.getDeploy(ctx, deploy.ID).Status)
	require.Equal(e.T(), app.StatusNotAttempted, e.stepByName(ctx, flw.ID, "post-hook").Status.Status)
	require.Equal(e.T(), app.StatusNotAttempted, e.stepByName(ctx, flw.ID, "g2-step").Status.Status)
	e.assertTemporalDrained(ctx, flw.ID)
}

func (e *FlowTestSuite) TestGracefulCancelStopsAutoRetryInActiveGroup() {
	ctx := e.service.Seed.EnsureAccount(e.T().Context(), e.T())
	ctx = e.service.Seed.EnsureOrg(ctx, e.T())
	ownerID, ownerType := newTestOwner()

	flw, queueID := e.setupFlowTest(ctx, ownerID, ownerType, []app.WorkflowStep{
		{Name: "pre-hook", Idx: 100, GroupIdx: 1, ExecutionType: app.WorkflowStepExecutionTypeSystem,
			QueueSignal: &signaldb.SignalData{Signal: &DelaySignal{Duration: 3 * time.Second}}},
		{Name: "plan", Idx: 110, GroupIdx: 1, ExecutionType: app.WorkflowStepExecutionTypeSystem,
			QueueSignal: &signaldb.SignalData{Signal: &AutoRetrySignal{}}},
		{Name: "apply", Idx: 120, GroupIdx: 1, ExecutionType: app.WorkflowStepExecutionTypeSystem,
			QueueSignal: &signaldb.SignalData{Signal: &SuccessSignal{}}},
		{Name: "g2-step", Idx: 200, GroupIdx: 2, ExecutionType: app.WorkflowStepExecutionTypeSystem,
			QueueSignal: &signaldb.SignalData{Signal: &SuccessSignal{}}},
	})
	e.enqueueFlow(ctx, queueID, flw, ownerID, ownerType)
	e.waitForStepInProgress(ctx, flw.ID, "pre-hook")

	resp, err := e.service.FlowClient.GracefulCancelWorkflow(ctx, &flowclient.GracefulCancelWorkflowRequest{
		InstallWorkflowID: flw.ID,
	})
	require.NoError(e.T(), err)
	require.True(e.T(), resp.Draining)

	e.waitForWorkflowStatus(ctx, flw.ID, app.StatusCancelled)
	steps := e.getStepsByWorkflow(ctx, flw.ID)
	planCount := 0
	for _, s := range steps {
		if s.Name == "plan" {
			planCount++
			require.Equal(e.T(), app.StatusError, s.Status.Status)
			require.Equal(e.T(), string(directive.StepStop), s.ResultDirective)
		}
	}
	require.Equal(e.T(), 1, planCount)
	require.Equal(e.T(), app.StatusDiscarded, e.stepByName(ctx, flw.ID, "apply").Status.Status)
	require.Equal(e.T(), app.StatusNotAttempted, e.stepByName(ctx, flw.ID, "g2-step").Status.Status)
	e.assertTemporalDrained(ctx, flw.ID)
}

func (e *FlowTestSuite) TestGracefulCancelContinuesPastSkipOnFailureHook() {
	ctx := e.service.Seed.EnsureAccount(e.T().Context(), e.T())
	ctx = e.service.Seed.EnsureOrg(ctx, e.T())
	ownerID, ownerType := newTestOwner()

	flw, queueID := e.setupFlowTest(ctx, ownerID, ownerType, []app.WorkflowStep{
		{Name: "pre-hook", Idx: 100, GroupIdx: 1, ExecutionType: app.WorkflowStepExecutionTypeSystem,
			QueueSignal: &signaldb.SignalData{Signal: &DelaySignal{Duration: 3 * time.Second}}},
		{Name: "optional-hook", Idx: 110, GroupIdx: 1, ExecutionType: app.WorkflowStepExecutionTypeSystem,
			SkipOnFailure: true,
			QueueSignal:   &signaldb.SignalData{Signal: &SkippableFailSignal{}}},
		{Name: "apply", Idx: 120, GroupIdx: 1, ExecutionType: app.WorkflowStepExecutionTypeSystem,
			QueueSignal: &signaldb.SignalData{Signal: &SuccessSignal{}}},
		{Name: "g2-step", Idx: 200, GroupIdx: 2, ExecutionType: app.WorkflowStepExecutionTypeSystem,
			QueueSignal: &signaldb.SignalData{Signal: &SuccessSignal{}}},
	})
	e.enqueueFlow(ctx, queueID, flw, ownerID, ownerType)
	e.waitForStepInProgress(ctx, flw.ID, "pre-hook")

	resp, err := e.service.FlowClient.GracefulCancelWorkflow(ctx, &flowclient.GracefulCancelWorkflowRequest{
		InstallWorkflowID: flw.ID,
	})
	require.NoError(e.T(), err)
	require.True(e.T(), resp.Draining)

	e.waitForWorkflowStatus(ctx, flw.ID, app.StatusCancelled)
	require.Equal(e.T(), app.StatusError, e.stepByName(ctx, flw.ID, "optional-hook").Status.Status)
	require.Equal(e.T(), app.StatusSuccess, e.stepByName(ctx, flw.ID, "apply").Status.Status)
	require.Equal(e.T(), app.StatusNotAttempted, e.stepByName(ctx, flw.ID, "g2-step").Status.Status)
	e.assertTemporalDrained(ctx, flw.ID)
}

func (e *FlowTestSuite) TestGracefulCancelParkedWorkflowIsImmediate() {
	e.T().Run("awaiting approval", func(t *testing.T) {
		ctx := e.service.Seed.EnsureAccount(t.Context(), t)
		ctx = e.service.Seed.EnsureOrg(ctx, t)
		ownerID, ownerType := newTestOwner()
		steps := []app.WorkflowStep{
			approvalStep("approve-me", 1, signaldb.SignalData{Signal: &ApprovalInnerSignal{}}),
			{Name: "after", Idx: 200, GroupIdx: 2, ExecutionType: app.WorkflowStepExecutionTypeSystem,
				QueueSignal: &signaldb.SignalData{Signal: &SuccessSignal{}}},
		}
		flw, queueID := e.setupLifecycleTest(ctx, ownerID, ownerType, steps)
		e.seedApproval(ctx, &steps[0])
		e.enqueueLifecycleFlow(ctx, queueID, flw, ownerID, ownerType)
		e.awaitApprovalParked(ctx, flw, steps[0].ID)

		resp, err := e.service.FlowClient.GracefulCancelWorkflow(ctx, &flowclient.GracefulCancelWorkflowRequest{
			InstallWorkflowID: flw.ID,
		})
		require.NoError(t, err)
		require.False(t, resp.Draining)
		e.waitForWorkflowStatus(ctx, flw.ID, app.StatusCancelled)
		require.Equal(t, app.StatusCancelled, e.getStep(ctx, steps[0].ID).Status.Status)
		require.Equal(t, app.StatusNotAttempted, e.stepByName(ctx, flw.ID, "after").Status.Status)
		e.assertTemporalDrained(ctx, flw.ID)
	})

	e.T().Run("awaiting manual retry", func(t *testing.T) {
		ctx := e.service.Seed.EnsureAccount(t.Context(), t)
		ctx = e.service.Seed.EnsureOrg(ctx, t)
		ownerID, ownerType := newTestOwner()
		flw, queueID := e.setupLifecycleTest(ctx, ownerID, ownerType, []app.WorkflowStep{
			{Name: "retry-me", Idx: 100, GroupIdx: 1, ExecutionType: app.WorkflowStepExecutionTypeSystem,
				QueueSignal: &signaldb.SignalData{Signal: &ManualRetrySignal{}}},
			{Name: "after", Idx: 200, GroupIdx: 2, ExecutionType: app.WorkflowStepExecutionTypeSystem,
				QueueSignal: &signaldb.SignalData{Signal: &SuccessSignal{}}},
		})
		e.enqueueLifecycleFlow(ctx, queueID, flw, ownerID, ownerType)
		e.waitForWorkflowStatus(ctx, flw.ID, app.StatusFailedPendingRetry)

		resp, err := e.service.FlowClient.GracefulCancelWorkflow(ctx, &flowclient.GracefulCancelWorkflowRequest{
			InstallWorkflowID: flw.ID,
		})
		require.NoError(t, err)
		require.False(t, resp.Draining)
		e.waitForWorkflowStatus(ctx, flw.ID, app.StatusCancelled)
		require.Equal(t, app.StatusNotAttempted, e.stepByName(ctx, flw.ID, "after").Status.Status)
		e.assertTemporalDrained(ctx, flw.ID)
	})
}

func (e *FlowTestSuite) TestGracefulCancelForceCancelFallback() {
	ctx := e.service.Seed.EnsureAccount(e.T().Context(), e.T())
	ctx = e.service.Seed.EnsureOrg(ctx, e.T())
	ownerID, ownerType := newTestOwner()

	flw, queueID := e.setupFlowTest(ctx, ownerID, ownerType, []app.WorkflowStep{
		{Name: "stuck-step", Idx: 100, GroupIdx: 1, ExecutionType: app.WorkflowStepExecutionTypeSystem,
			QueueSignal: &signaldb.SignalData{Signal: &CancellableTestSignal{}}},
		{Name: "g2-step", Idx: 200, GroupIdx: 2, ExecutionType: app.WorkflowStepExecutionTypeSystem,
			QueueSignal: &signaldb.SignalData{Signal: &SuccessSignal{}}},
	})
	e.enqueueFlow(ctx, queueID, flw, ownerID, ownerType)
	e.waitForStepInProgress(ctx, flw.ID, "stuck-step")

	resp, err := e.service.FlowClient.GracefulCancelWorkflow(ctx, &flowclient.GracefulCancelWorkflowRequest{
		InstallWorkflowID: flw.ID,
	})
	require.NoError(e.T(), err)
	require.True(e.T(), resp.Draining)
	require.Equal(e.T(), app.StatusInProgress, e.stepByName(ctx, flw.ID, "stuck-step").Status.Status)

	_, err = e.service.FlowClient.CancelWorkflow(ctx, &flowclient.CancelWorkflowRequest{
		InstallWorkflowID: flw.ID,
	})
	require.NoError(e.T(), err)

	e.waitForWorkflowStatus(ctx, flw.ID, app.StatusCancelled)
	require.Equal(e.T(), app.StatusCancelled, e.stepByName(ctx, flw.ID, "stuck-step").Status.Status)
	require.Equal(e.T(), app.StatusNotAttempted, e.stepByName(ctx, flw.ID, "g2-step").Status.Status)
	e.assertTemporalDrained(ctx, flw.ID)
}

func (e *FlowTestSuite) TestGracefulCancelCancelsPlanRequiringApprovalMidDrain() {
	ctx := e.service.Seed.EnsureAccount(e.T().Context(), e.T())
	ctx = e.service.Seed.EnsureOrg(ctx, e.T())
	ownerID, ownerType := newTestOwner()

	steps := []app.WorkflowStep{
		{Name: "pre-hook", Idx: 100, GroupIdx: 1, ExecutionType: app.WorkflowStepExecutionTypeSystem,
			QueueSignal: &signaldb.SignalData{Signal: &DelaySignal{Duration: 3 * time.Second}}},
		{Name: "plan", Idx: 110, GroupIdx: 1, ExecutionType: app.WorkflowStepExecutionTypeApproval,
			Retryable: true, Skippable: true,
			QueueSignal: &signaldb.SignalData{Signal: &ApprovalInnerSignal{}}},
		{Name: "apply", Idx: 120, GroupIdx: 1, ExecutionType: app.WorkflowStepExecutionTypeSystem,
			QueueSignal: &signaldb.SignalData{Signal: &SuccessSignal{}}},
		{Name: "g2-step", Idx: 200, GroupIdx: 2, ExecutionType: app.WorkflowStepExecutionTypeSystem,
			QueueSignal: &signaldb.SignalData{Signal: &SuccessSignal{}}},
	}
	flw, queueID := e.setupLifecycleTest(ctx, ownerID, ownerType, steps)
	e.seedApproval(ctx, &steps[1])
	e.enqueueLifecycleFlow(ctx, queueID, flw, ownerID, ownerType)
	e.waitForStepInProgress(ctx, flw.ID, "pre-hook")

	resp, err := e.service.FlowClient.GracefulCancelWorkflow(ctx, &flowclient.GracefulCancelWorkflowRequest{
		InstallWorkflowID: flw.ID,
	})
	require.NoError(e.T(), err)
	require.True(e.T(), resp.Draining)

	e.waitForWorkflowStatus(ctx, flw.ID, app.StatusCancelled)
	require.Equal(e.T(), app.StatusSuccess, e.stepByName(ctx, flw.ID, "pre-hook").Status.Status)
	require.Equal(e.T(), app.StatusCancelled, e.stepByName(ctx, flw.ID, "plan").Status.Status)
	require.Equal(e.T(), app.StatusCancelled, e.stepByName(ctx, flw.ID, "apply").Status.Status)
	require.Equal(e.T(), app.StatusNotAttempted, e.stepByName(ctx, flw.ID, "g2-step").Status.Status)
	e.assertTemporalDrained(ctx, flw.ID)
}

func (e *FlowTestSuite) TestGracefulCancelStopsGroupRetryFailureInActiveGroup() {
	ctx := e.service.Seed.EnsureAccount(e.T().Context(), e.T())
	ctx = e.service.Seed.EnsureOrg(ctx, e.T())
	ownerID, ownerType := newTestOwner()
	deploy := e.seedDeployTarget(ctx, app.InstallDeployStatusError)

	flw, queueID := e.setupFlowTest(ctx, ownerID, ownerType, []app.WorkflowStep{
		{Name: "pre-hook", Idx: 100, GroupIdx: 1, ExecutionType: app.WorkflowStepExecutionTypeSystem,
			QueueSignal: &signaldb.SignalData{Signal: &DelaySignal{Duration: 3 * time.Second}}},
		{Name: "apply", Idx: 110, GroupIdx: 1, ExecutionType: app.WorkflowStepExecutionTypeSystem,
			StepTargetID: deploy.ID, StepTargetType: "install_deploys",
			QueueSignal: &signaldb.SignalData{Signal: &RetryGroupSignal{}}},
		{Name: "post-hook", Idx: 120, GroupIdx: 1, ExecutionType: app.WorkflowStepExecutionTypeSystem,
			QueueSignal: &signaldb.SignalData{Signal: &SuccessSignal{}}},
		{Name: "g2-step", Idx: 200, GroupIdx: 2, ExecutionType: app.WorkflowStepExecutionTypeSystem,
			QueueSignal: &signaldb.SignalData{Signal: &SuccessSignal{}}},
	})
	e.enqueueFlow(ctx, queueID, flw, ownerID, ownerType)
	e.waitForStepInProgress(ctx, flw.ID, "pre-hook")

	resp, err := e.service.FlowClient.GracefulCancelWorkflow(ctx, &flowclient.GracefulCancelWorkflowRequest{
		InstallWorkflowID: flw.ID,
	})
	require.NoError(e.T(), err)
	require.True(e.T(), resp.Draining)

	e.waitForWorkflowStatus(ctx, flw.ID, app.StatusCancelled)
	applyCount := 0
	for _, s := range e.getStepsByWorkflow(ctx, flw.ID) {
		if s.Name == "apply" {
			applyCount++
			require.Equal(e.T(), app.StatusError, s.Status.Status)
			require.Equal(e.T(), string(directive.StepStop), s.ResultDirective)
		}
	}
	require.Equal(e.T(), 1, applyCount)
	require.Equal(e.T(), app.InstallDeployStatusError, e.getDeploy(ctx, deploy.ID).Status)
	require.Equal(e.T(), app.StatusDiscarded, e.stepByName(ctx, flw.ID, "post-hook").Status.Status)
	require.Equal(e.T(), app.StatusNotAttempted, e.stepByName(ctx, flw.ID, "g2-step").Status.Status)
	e.assertTemporalDrained(ctx, flw.ID)
}

func (e *FlowTestSuite) TestGracefulCancelPreservesTerminalStopInActiveGroup() {
	ctx := e.service.Seed.EnsureAccount(e.T().Context(), e.T())
	ctx = e.service.Seed.EnsureOrg(ctx, e.T())
	ownerID, ownerType := newTestOwner()

	flw, queueID := e.setupFlowTest(ctx, ownerID, ownerType, []app.WorkflowStep{
		{Name: "pre-hook", Idx: 100, GroupIdx: 1, ExecutionType: app.WorkflowStepExecutionTypeSystem,
			QueueSignal: &signaldb.SignalData{Signal: &DelaySignal{Duration: 3 * time.Second}}},
		{Name: "plan", Idx: 110, GroupIdx: 1, ExecutionType: app.WorkflowStepExecutionTypeSystem,
			QueueSignal: &signaldb.SignalData{Signal: &SkippableFailSignal{}}},
		{Name: "apply", Idx: 120, GroupIdx: 1, ExecutionType: app.WorkflowStepExecutionTypeSystem,
			QueueSignal: &signaldb.SignalData{Signal: &SuccessSignal{}}},
		{Name: "g2-step", Idx: 200, GroupIdx: 2, ExecutionType: app.WorkflowStepExecutionTypeSystem,
			QueueSignal: &signaldb.SignalData{Signal: &SuccessSignal{}}},
	})
	e.enqueueFlow(ctx, queueID, flw, ownerID, ownerType)
	e.waitForStepInProgress(ctx, flw.ID, "pre-hook")

	resp, err := e.service.FlowClient.GracefulCancelWorkflow(ctx, &flowclient.GracefulCancelWorkflowRequest{
		InstallWorkflowID: flw.ID,
	})
	require.NoError(e.T(), err)
	require.True(e.T(), resp.Draining)

	e.waitForWorkflowStatus(ctx, flw.ID, app.StatusError)
	require.Equal(e.T(), app.StatusError, e.stepByName(ctx, flw.ID, "plan").Status.Status)
	require.Equal(e.T(), app.StatusDiscarded, e.stepByName(ctx, flw.ID, "apply").Status.Status)
	require.Equal(e.T(), app.StatusNotAttempted, e.stepByName(ctx, flw.ID, "g2-step").Status.Status)
	require.False(e.T(), e.getWorkflow(ctx, flw.ID).FinishedAt.IsZero())
	e.assertTemporalDrained(ctx, flw.ID)
}

func (e *FlowTestSuite) TestGracefulCancelLastGroupSucceeds() {
	ctx := e.service.Seed.EnsureAccount(e.T().Context(), e.T())
	ctx = e.service.Seed.EnsureOrg(ctx, e.T())
	ownerID, ownerType := newTestOwner()

	flw, queueID := e.setupFlowTest(ctx, ownerID, ownerType, []app.WorkflowStep{
		{Name: "pre-hook", Idx: 100, GroupIdx: 1, ExecutionType: app.WorkflowStepExecutionTypeSystem,
			QueueSignal: &signaldb.SignalData{Signal: &DelaySignal{Duration: 3 * time.Second}}},
		{Name: "apply", Idx: 110, GroupIdx: 1, ExecutionType: app.WorkflowStepExecutionTypeSystem,
			QueueSignal: &signaldb.SignalData{Signal: &SuccessSignal{}}},
	})
	e.enqueueFlow(ctx, queueID, flw, ownerID, ownerType)
	e.waitForStepInProgress(ctx, flw.ID, "pre-hook")

	first, err := e.service.FlowClient.GracefulCancelWorkflow(ctx, &flowclient.GracefulCancelWorkflowRequest{
		InstallWorkflowID: flw.ID,
	})
	require.NoError(e.T(), err)
	require.True(e.T(), first.Draining)

	second, err := e.service.FlowClient.GracefulCancelWorkflow(ctx, &flowclient.GracefulCancelWorkflowRequest{
		InstallWorkflowID: flw.ID,
	})
	require.NoError(e.T(), err)
	require.True(e.T(), second.Draining)

	e.waitForWorkflowStatus(ctx, flw.ID, app.StatusSuccess)
	require.Equal(e.T(), app.StatusSuccess, e.stepByName(ctx, flw.ID, "pre-hook").Status.Status)
	require.Equal(e.T(), app.StatusSuccess, e.stepByName(ctx, flw.ID, "apply").Status.Status)
	e.assertTemporalDrained(ctx, flw.ID)
}

func (e *FlowTestSuite) TestGracefulCancelFifthAndFinalGroupSucceeds() {
	ctx := e.service.Seed.EnsureAccount(e.T().Context(), e.T())
	ctx = e.service.Seed.EnsureOrg(ctx, e.T())
	ownerID, ownerType := newTestOwner()

	flw, queueID := e.setupFlowTest(ctx, ownerID, ownerType, []app.WorkflowStep{
		{Name: "g1-step", Idx: 100, GroupIdx: 1, ExecutionType: app.WorkflowStepExecutionTypeSystem,
			QueueSignal: &signaldb.SignalData{Signal: &SuccessSignal{}}},
		{Name: "g2-step", Idx: 200, GroupIdx: 2, ExecutionType: app.WorkflowStepExecutionTypeSystem,
			QueueSignal: &signaldb.SignalData{Signal: &SuccessSignal{}}},
		{Name: "g3-step", Idx: 300, GroupIdx: 3, ExecutionType: app.WorkflowStepExecutionTypeSystem,
			QueueSignal: &signaldb.SignalData{Signal: &SuccessSignal{}}},
		{Name: "g4-step", Idx: 400, GroupIdx: 4, ExecutionType: app.WorkflowStepExecutionTypeSystem,
			QueueSignal: &signaldb.SignalData{Signal: &SuccessSignal{}}},
		{Name: "g5-step", Idx: 500, GroupIdx: 5, ExecutionType: app.WorkflowStepExecutionTypeSystem,
			QueueSignal: &signaldb.SignalData{Signal: &DelaySignal{Duration: 3 * time.Second}}},
	})
	e.enqueueFlow(ctx, queueID, flw, ownerID, ownerType)
	e.waitForStepInProgress(ctx, flw.ID, "g5-step")

	resp, err := e.service.FlowClient.GracefulCancelWorkflow(ctx, &flowclient.GracefulCancelWorkflowRequest{
		InstallWorkflowID: flw.ID,
	})
	require.NoError(e.T(), err)
	require.True(e.T(), resp.Draining)

	e.waitForWorkflowStatus(ctx, flw.ID, app.StatusSuccess)
	for _, name := range []string{"g1-step", "g2-step", "g3-step", "g4-step", "g5-step"} {
		require.Equal(e.T(), app.StatusSuccess, e.stepByName(ctx, flw.ID, name).Status.Status, name)
	}
	require.False(e.T(), e.getWorkflow(ctx, flw.ID).FinishedAt.IsZero())
	e.assertTemporalDrained(ctx, flw.ID)
}

func (e *FlowTestSuite) TestGracefulCancelBeatsPauseAndCancelsColdPausedWorkflow() {
	e.T().Run("pause then graceful cancel during active group", func(t *testing.T) {
		ctx := e.service.Seed.EnsureAccount(t.Context(), t)
		ctx = e.service.Seed.EnsureOrg(ctx, t)
		ownerID, ownerType := newTestOwner()

		flw, queueID := e.setupFlowTest(ctx, ownerID, ownerType, []app.WorkflowStep{
			{Name: "g1-step", Idx: 100, GroupIdx: 1, ExecutionType: app.WorkflowStepExecutionTypeSystem,
				QueueSignal: &signaldb.SignalData{Signal: &DelaySignal{Duration: 3 * time.Second}}},
			{Name: "g2-step", Idx: 200, GroupIdx: 2, ExecutionType: app.WorkflowStepExecutionTypeSystem,
				QueueSignal: &signaldb.SignalData{Signal: &SuccessSignal{}}},
		})
		e.enqueueFlow(ctx, queueID, flw, ownerID, ownerType)
		e.waitForStepInProgress(ctx, flw.ID, "g1-step")

		require.NoError(t, e.service.FlowClient.PauseWorkflow(ctx, &flowclient.PauseWorkflowRequest{
			InstallWorkflowID: flw.ID,
		}))
		resp, err := e.service.FlowClient.GracefulCancelWorkflow(ctx, &flowclient.GracefulCancelWorkflowRequest{
			InstallWorkflowID: flw.ID,
		})
		require.NoError(t, err)
		require.True(t, resp.Draining)

		e.waitForWorkflowStatus(ctx, flw.ID, app.StatusCancelled)
		require.Equal(t, app.StatusSuccess, e.stepByName(ctx, flw.ID, "g1-step").Status.Status)
		require.Equal(t, app.StatusNotAttempted, e.stepByName(ctx, flw.ID, "g2-step").Status.Status)
		e.assertTemporalDrained(ctx, flw.ID)
	})

	e.T().Run("graceful cancel after cold pause drain", func(t *testing.T) {
		ctx := e.service.Seed.EnsureAccount(t.Context(), t)
		ctx = e.service.Seed.EnsureOrg(ctx, t)
		ownerID, ownerType := newTestOwner()

		flw, queueID := e.setupFlowTest(ctx, ownerID, ownerType, []app.WorkflowStep{
			{Name: "g1-step", Idx: 100, GroupIdx: 1, ExecutionType: app.WorkflowStepExecutionTypeSystem,
				QueueSignal: &signaldb.SignalData{Signal: &DelaySignal{Duration: 3 * time.Second}}},
			{Name: "g2-step", Idx: 200, GroupIdx: 2, ExecutionType: app.WorkflowStepExecutionTypeSystem,
				QueueSignal: &signaldb.SignalData{Signal: &SuccessSignal{}}},
			{Name: "g3-step", Idx: 300, GroupIdx: 3, ExecutionType: app.WorkflowStepExecutionTypeSystem,
				QueueSignal: &signaldb.SignalData{Signal: &SuccessSignal{}}},
		})
		e.enqueueFlow(ctx, queueID, flw, ownerID, ownerType)
		e.waitForStepInProgress(ctx, flw.ID, "g1-step")

		require.NoError(t, e.service.FlowClient.PauseWorkflow(ctx, &flowclient.PauseWorkflowRequest{
			InstallWorkflowID: flw.ID,
		}))
		e.waitForStepStatus(ctx, e.stepByName(ctx, flw.ID, "g1-step").ID, app.StatusSuccess)
		e.assertTemporalDrained(ctx, flw.ID)

		resp, err := e.service.FlowClient.GracefulCancelWorkflow(ctx, &flowclient.GracefulCancelWorkflowRequest{
			InstallWorkflowID: flw.ID,
		})
		require.NoError(t, err)
		require.False(t, resp.Draining)
		e.waitForWorkflowStatus(ctx, flw.ID, app.StatusCancelled)
		require.Equal(t, app.StatusSuccess, e.stepByName(ctx, flw.ID, "g1-step").Status.Status)
		require.NotEqual(t, app.StatusSuccess, e.stepByName(ctx, flw.ID, "g2-step").Status.Status)
		require.Equal(t, app.StatusNotAttempted, e.stepByName(ctx, flw.ID, "g3-step").Status.Status)
		e.assertTemporalDrained(ctx, flw.ID)
	})
}

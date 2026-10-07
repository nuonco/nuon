package executeflow

import (
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/flow/directive"
	"github.com/pkg/errors"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/callback"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/flow/signals/executeworkflowstepgroup"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/client"
	sharedactivities "github.com/nuonco/nuon/services/ctl-api/internal/pkg/workflows/activities"
	workflowactivities "github.com/nuonco/nuon/services/ctl-api/internal/pkg/workflows/workflow/activities"
)

// executeGroup enqueues an execute-workflow-step-group signal and awaits its
// completion via the framework's built-in finished handler. Returns the group's
// directive by reading the step group's ResultDirective from the DB after the
// signal finishes. Falls back to reading the workflow's ResultDirective for
// backward compatibility with synthetic groups that have no ID.
func (s *Signal) executeGroup(ctx workflow.Context, group *app.WorkflowStepGroup, flw *app.Workflow) (string, error) {
	logger := workflow.GetLogger(ctx)
	cfg := s.stepConfig()

	sig := &executeworkflowstepgroup.Signal{
		WorkflowID:          flw.ID,
		StepGroupID:         group.ID,
		GroupIdx:            group.GroupIdx,
		OwnerID:             cfg.OwnerID,
		OwnerType:           cfg.OwnerType,
		QueueName:           cfg.QueueName,
		TargetQueueName:     cfg.TargetQueueName,
		Parallel:            group.Parallel,
		DerivedTimeout:      group.Timeout,
		ResidentFlow:        s.Resident,
		DependencyScheduled: group.DependsOn != nil,
	}

	signalOwnerID := group.ID
	signalOwnerType := "workflow_step_groups"
	if signalOwnerID == "" {
		signalOwnerID = flw.ID
		signalOwnerType = "install_workflows"
	}

	logger.Info("dispatching group signal",
		"group_idx", group.GroupIdx,
		"step_group_id", group.ID,
		"workflow_id", flw.ID,
		"parallel", group.Parallel,
		"queue", cfg.QueueName,
	)

	s.groupDispatchSeq++
	cb := callback.NewAttempt(ctx, signalOwnerID, s.groupDispatchSeq)
	s.groupsDispatching++
	enqueueResp, err := sharedactivities.AwaitEnqueueSignalToOwner(ctx, &sharedactivities.EnqueueSignalToOwnerRequest{
		OwnerID:         cfg.OwnerID,
		OwnerType:       cfg.OwnerType,
		QueueName:       cfg.GroupQueueName,
		Signal:          sig,
		SignalOwnerID:   signalOwnerID,
		SignalOwnerType: signalOwnerType,
		Callback:        cb,
	})
	s.groupsDispatching--
	if err != nil {
		return "", errors.Wrapf(err, "unable to enqueue group signal for group %d", group.GroupIdx)
	}

	// Track the active group so cancel-workflow can propagate.
	if group.DependsOn != nil {
		if s.activeComponentGroups == nil {
			s.activeComponentGroups = make(map[string]string)
		}
		s.activeComponentGroups[group.ID] = enqueueResp.QueueSignalID
		defer delete(s.activeComponentGroups, group.ID)
		if s.intent == cancelIntent {
			cancelCtx, cancel := workflow.NewDisconnectedContext(ctx)
			defer cancel()
			if _, err := client.AwaitCancelSignal(cancelCtx, enqueueResp.QueueSignalID); err != nil {
				return "", err
			}
		}
	} else {
		s.activeGroupQueueSignalID = enqueueResp.QueueSignalID
		defer func() { s.activeGroupQueueSignalID = "" }()
	}

	// Bound by the group's derived timeout; fall back to the human-wait cap when unset.
	groupTimeout := group.Timeout
	if groupTimeout == 0 {
		groupTimeout = callback.FallbackAwaitTimeout
	}
	_, err = callback.AwaitWithTimeout(ctx, cb, groupTimeout)
	if err != nil {
		var failure *temporal.ApplicationError
		if group.DependsOn != nil && errors.As(err, &failure) && (failure.Type() == "SIGNAL_FAILED" || failure.Type() == callback.CancelledErrType) {
			return string(directive.GroupStop), err
		}
		if ctx.Err() != nil {
			cancelCtx, cancelCtxCancel := workflow.NewDisconnectedContext(ctx)
			defer cancelCtxCancel()
			client.AwaitCancelSignal(cancelCtx, enqueueResp.QueueSignalID)
		}
		return "", errors.Wrapf(err, "group signal failed for group %d", group.GroupIdx)
	}

	// Read the directive from the step group after the group finishes.
	// Falls back to reading from the workflow for synthetic groups.
	if group.ID != "" {
		updatedGroup, err := workflowactivities.AwaitPkgWorkflowsFlowGetFlowStepGroupByID(ctx, group.ID)
		if err != nil {
			return "", errors.Wrap(err, "unable to re-fetch step group after group")
		}
		return updatedGroup.ResultDirective, nil
	}

	updatedFlw, err := workflowactivities.AwaitPkgWorkflowsFlowGetFlowByID(ctx, flw.ID)
	if err != nil {
		return "", errors.Wrap(err, "unable to re-fetch workflow after group")
	}
	return updatedFlw.ResultDirective, nil
}

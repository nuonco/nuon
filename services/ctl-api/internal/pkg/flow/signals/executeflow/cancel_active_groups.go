package executeflow

import (
	"sort"

	"go.temporal.io/sdk/workflow"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/flow/directive"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/client"
	workflowactivities "github.com/nuonco/nuon/services/ctl-api/internal/pkg/workflows/workflow/activities"
)

func (s *Signal) cancelActiveGroups(ctx workflow.Context) {
	if s.activeGroupQueueSignalID != "" {
		client.AwaitCancelSignal(ctx, s.activeGroupQueueSignalID)
	}
	ids := make([]string, 0, len(s.activeComponentGroups))
	for _, id := range s.activeComponentGroups {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		if _, err := client.AwaitCancelSignal(ctx, id); err != nil {
			workflow.GetLogger(ctx).Error("unable to cancel active component group", "queue_signal_id", id, "error", err)
		}
	}
}

func (s *Signal) cancelResidentDependencies(ctx workflow.Context) (bool, error) {
	if workflow.GetVersion(ctx, "component-wave-cancellation-v1", workflow.DefaultVersion, 1) == workflow.DefaultVersion {
		return false, nil
	}
	groups, err := workflowactivities.AwaitPkgWorkflowsFlowGetFlowStepGroups(ctx, s.WorkflowID)
	if err != nil {
		return false, err
	}
	hasDependencies := false
	for _, group := range groups {
		hasDependencies = hasDependencies || group.DependsOn != nil
	}
	if !hasDependencies {
		return false, nil
	}
	if err := s.finalizeCancellation(ctx); err != nil {
		return true, err
	}
	s.cancelActiveGroups(ctx)
	steps, err := workflowactivities.AwaitPkgWorkflowsFlowGetFlowSteps(ctx, workflowactivities.GetFlowStepsRequest{FlowID: s.WorkflowID})
	if err != nil {
		return true, err
	}
	selected := make(map[string]*app.WorkflowStep)
	var fallback *app.WorkflowStep
	for i := range steps {
		step := &steps[i]
		if step.Retried || (isStepTerminal(step.Status.Status) && directive.Step(step.ResultDirective) != directive.StepAwaitRetry) {
			continue
		}
		if fallback == nil || step.GroupIdx < fallback.GroupIdx {
			fallback = step
		}
		if step.Status.Status != app.StatusPending && selected[step.WorkflowStepGroupID] == nil {
			selected[step.WorkflowStepGroupID] = step
		}
	}
	if fallback != nil && len(selected) == 0 {
		selected[fallback.WorkflowStepGroupID] = fallback
	}
	for _, group := range groups {
		step := selected[group.ID]
		if step == nil {
			continue
		}
		if _, err := workflowactivities.AwaitForwardCancelStepToGroup(ctx, workflowactivities.ForwardCancelStepToGroupRequest{
			StepID: step.ID, StepGroupID: group.ID,
		}); err != nil {
			workflow.GetLogger(ctx).Warn("unable to forward cancellation to component group", "step_group_id", group.ID, "error", err)
		}
	}
	for _, group := range groups {
		if step := selected[group.ID]; step != nil {
			if err := s.cancelTarget(ctx, step); err != nil {
				return true, err
			}
		}
	}
	return true, s.settleCancellation(ctx, selected, nil)
}

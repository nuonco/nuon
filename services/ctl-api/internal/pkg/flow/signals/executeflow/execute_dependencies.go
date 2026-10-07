package executeflow

import (
	"fmt"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/flow"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/flow/directive"
	statusactivities "github.com/nuonco/nuon/services/ctl-api/internal/pkg/workflows/status/activities"
	workflowactivities "github.com/nuonco/nuon/services/ctl-api/internal/pkg/workflows/workflow/activities"
	"go.temporal.io/sdk/workflow"
)

func (s *Signal) executeDependencies(ctx workflow.Context, groups []app.WorkflowStepGroup, flw *app.Workflow) groupResult {
	steps, err := workflowactivities.AwaitPkgWorkflowsFlowGetFlowSteps(ctx, workflowactivities.GetFlowStepsRequest{FlowID: flw.ID})
	if err != nil {
		return groupResult{Group: groups[0], Err: err}
	}
	results := dependencySnapshot(groups, steps)
	return s.runDependencies(ctx, results, func(gCtx workflow.Context, group app.WorkflowStepGroup) groupResult {
		for {
			if s.intent != runIntent {
				return groupResult{Group: group}
			}
			d, err := s.executeGroup(gCtx, &group, flw)
			if err != nil && directive.Group(d) == directive.GroupStop && s.intent != cancelIntent {
				return stopDependency(gCtx, group, flow.NewFlowStoppedErr("", err.Error()))
			}
			if err != nil || directive.Group(d) != directive.GroupRetryGroup {
				if d == "" && err == nil {
					err = fmt.Errorf("group %d returned no directive", group.GroupIdx)
				}
				return groupResult{Group: group, Directive: directive.Group(d), Err: err}
			}
			if s.intent >= drainIntent {
				return groupResult{Group: group, Directive: directive.GroupStop}
			}
			if err := s.cloneGroupForRetry(gCtx, group.GroupIdx); err != nil {
				if stop, ok := err.(*flow.FlowStoppedErr); ok {
					return stopDependency(gCtx, group, stop)
				}
				return groupResult{Group: group, Err: err}
			}
			updated, err := workflowactivities.AwaitPkgWorkflowsFlowGetFlowStepGroups(gCtx, flw.ID)
			if err != nil {
				return groupResult{Group: group, Err: err}
			}
			oldID := group.ID
			for _, candidate := range updated {
				if candidate.GroupIdx == group.GroupIdx && candidate.ID != oldID {
					group = candidate
					break
				}
			}
			if group.ID == oldID {
				return groupResult{Group: group, Err: fmt.Errorf("missing retry for group %d", group.GroupIdx)}
			}
		}
	})
}

func stopDependency(ctx workflow.Context, group app.WorkflowStepGroup, stop *flow.FlowStoppedErr) groupResult {
	if err := workflowactivities.AwaitPkgWorkflowsFlowUpdateFlowStepGroupResultDirective(ctx, workflowactivities.UpdateFlowStepGroupResultDirectiveRequest{StepGroupID: group.ID, Directive: string(directive.GroupStop)}); err != nil {
		return groupResult{Group: group, Err: err}
	}
	return groupResult{Group: group, Directive: directive.GroupStop, Err: stop}
}

func (s *Signal) runDependencies(ctx workflow.Context, results []groupResult, execute func(workflow.Context, app.WorkflowStepGroup) groupResult) groupResult {
	active := make(map[int]bool)
	changed := false
	var readErr error
	for {
		if s.resumeRequested && s.intent == runIntent && readErr == nil {
			s.resumeRequested = false
			readErr = s.refreshDependencies(ctx, results, active)
		}
		ready, outcome := scheduleGroups(results, active, componentConcurrency)
		if s.intent == runIntent && readErr == nil && ctx.Err() == nil {
			for _, i := range ready {
				active[i] = true
				workflow.Go(ctx, func(gCtx workflow.Context) {
					before := s.mutatingUpdatesStarted
					results[i] = execute(gCtx, results[i].Group)
					delete(active, i)
					changed = true
					if before != s.mutatingUpdatesStarted && (results[i].Directive == directive.GroupAwaitApproval || results[i].Directive == directive.GroupAwaitRetry) {
						s.resumeRequested = true
					}
				})
			}
		}
		if len(active) == 0 {
			if s.intent == cancelIntent || ctx.Err() != nil {
				return groupResult{Group: results[0].Group, Directive: directive.GroupStop, Err: ctx.Err()}
			}
			if readErr != nil {
				return groupResult{Group: results[0].Group, Err: readErr}
			}
			return outcome
		}
		changed = false
		if err := workflow.Await(ctx, func() bool { return changed || (s.resumeRequested && s.intent == runIntent && readErr == nil) }); err != nil {
			return groupResult{Group: results[0].Group, Err: err}
		}
	}
}

func (s *Signal) refreshDependencies(ctx workflow.Context, results []groupResult, active map[int]bool) error {
	parked := make([]int, 0, len(results))
	for i, r := range results {
		if !active[i] && (r.Directive == directive.GroupAwaitApproval || r.Directive == directive.GroupAwaitRetry || r.Directive == directive.GroupStop) {
			parked = append(parked, i)
		}
	}
	if len(parked) == 0 {
		return nil
	}
	if err := s.awaitResidentUpdates(ctx); err != nil {
		return err
	}
	groups, err := workflowactivities.AwaitPkgWorkflowsFlowGetFlowStepGroups(ctx, s.WorkflowID)
	if err != nil {
		return err
	}
	steps, err := workflowactivities.AwaitPkgWorkflowsFlowGetFlowSteps(ctx, workflowactivities.GetFlowStepsRequest{FlowID: s.WorkflowID})
	if err != nil {
		return err
	}
	byIndex := make(map[int]app.WorkflowStepGroup, len(groups))
	for _, g := range groups {
		byIndex[g.GroupIdx] = g
	}
	for _, i := range parked {
		r := results[i]
		g, ok := byIndex[r.Group.GroupIdx]
		if !ok {
			return fmt.Errorf("missing component group %d on resume", r.Group.GroupIdx)
		}
		d := groupOutcome(g, steps)
		if r.Directive == directive.GroupStop && r.Group.ID == g.ID && d != "" && d != directive.GroupContinue {
			continue
		}
		results[i] = groupResult{Group: g, Directive: d}
	}
	return nil
}

func (s *Signal) setDependencyStatus(ctx workflow.Context, status app.Status, description string) error {
	return statusactivities.AwaitPkgStatusUpdateFlowStatus(ctx, statusactivities.UpdateStatusRequest{
		ID: s.WorkflowID, Status: app.CompositeStatus{Status: status, StatusHumanDescription: description},
	})
}

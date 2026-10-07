package executeflow

import (
	"fmt"

	"go.temporal.io/sdk/workflow"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/flow"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/flow/directive"
	workflowactivities "github.com/nuonco/nuon/services/ctl-api/internal/pkg/workflows/workflow/activities"
)

const componentWaveConcurrency = 2

type waveResult struct {
	Group        app.WorkflowStepGroup
	Directive    directive.Group
	Err          error
	Undispatched []app.WorkflowStepGroup
}

func waveBounds(groups []app.WorkflowStepGroup, pos int) (int, int) {
	start, end := pos, pos+1
	if groups[pos].ExecutionWave == 0 {
		return start, end
	}
	for start > 0 && groups[start-1].ExecutionWave == groups[pos].ExecutionWave {
		start--
	}
	for end < len(groups) && groups[end].ExecutionWave == groups[pos].ExecutionWave {
		end++
	}
	return start, end
}

func waveGroupReady(group app.WorkflowStepGroup, steps []app.WorkflowStep) (bool, directive.Group) {
	pending, failed, unanswered := false, false, false
	for _, step := range steps {
		if step.WorkflowStepGroupID != group.ID || step.Retried {
			continue
		}
		if !isStepTerminal(step.Status.Status) {
			pending = true
		}
		if step.Status.Status == app.StatusError {
			failed = true
		}
		if step.Status.Status == app.AwaitingApproval && (step.Approval == nil || step.Approval.Response == nil) {
			unanswered = true
		}
	}
	if directive.Group(group.ResultDirective) == directive.GroupStop {
		return false, directive.GroupStop
	}
	if failed {
		return false, directive.GroupAwaitRetry
	}
	if unanswered {
		return false, directive.GroupAwaitApproval
	}
	if pending {
		return true, ""
	}
	if group.Status.Status == app.StatusFailedPendingRetry || group.Status.Status == app.StatusError {
		return false, directive.GroupAwaitRetry
	}
	return false, directive.GroupContinue
}

func (s *Signal) runWave(ctx workflow.Context, groups []app.WorkflowStepGroup, execute func(workflow.Context, app.WorkflowStepGroup) waveResult) waveResult {
	results := make([]waveResult, len(groups))
	completed := workflow.NewChannel(ctx)
	next, active, done := 0, 0, 0
	stopped := false
	finish := func(result waveResult) waveResult {
		result.Undispatched = groups[next:]
		return result
	}
	for done < len(groups) {
		for next < len(groups) && active < componentWaveConcurrency && !stopped && !s.cancelRequested && ctx.Err() == nil {
			index := next
			next++
			active++
			workflow.Go(ctx, func(gCtx workflow.Context) {
				results[index] = execute(gCtx, groups[index])
				completed.Send(gCtx, index)
			})
		}
		if active == 0 {
			break
		}
		var index int
		if !completed.Receive(ctx, &index) {
			return finish(waveResult{Group: groups[0], Directive: directive.GroupStop, Err: ctx.Err()})
		}
		active--
		done++
		result := results[index]
		if result.Err != nil || waveDirectivePriority(result.Directive) == 3 {
			stopped = true
		}
	}
	if s.cancelRequested || ctx.Err() != nil {
		return finish(waveResult{Group: groups[0], Directive: directive.GroupStop, Err: ctx.Err()})
	}
	chosen := waveResult{Group: groups[0], Directive: directive.GroupContinue}
	for _, result := range results[:next] {
		if result.Err != nil {
			return finish(result)
		}
		if waveDirectivePriority(result.Directive) > waveDirectivePriority(chosen.Directive) {
			chosen = result
		}
	}
	if waveDirectivePriority(chosen.Directive) == 3 && chosen.Directive != directive.GroupStop {
		chosen.Err = fmt.Errorf("unknown component group directive %q", chosen.Directive)
		chosen.Directive = directive.GroupStop
	}
	return finish(chosen)
}

func waveDirectivePriority(d directive.Group) int {
	switch d {
	case directive.GroupContinue, directive.GroupSkipGroup, "":
		return 0
	case directive.GroupAwaitApproval:
		return 1
	case directive.GroupAwaitRetry:
		return 2
	default:
		return 3
	}
}

func (s *Signal) executeWave(ctx workflow.Context, groups []app.WorkflowStepGroup, flw *app.Workflow) waveResult {
	steps, err := workflowactivities.AwaitPkgWorkflowsFlowGetFlowSteps(ctx, workflowactivities.GetFlowStepsRequest{FlowID: flw.ID})
	if err != nil {
		return waveResult{Group: groups[0], Err: err}
	}
	return s.runWave(ctx, groups, func(gCtx workflow.Context, group app.WorkflowStepGroup) waveResult {
		ready, d := waveGroupReady(group, steps)
		if !ready {
			return waveResult{Group: group, Directive: d}
		}
		for {
			if s.cancelRequested {
				return waveResult{Group: group, Directive: directive.GroupStop}
			}
			result, err := s.executeGroup(gCtx, &group, flw)
			if err != nil || directive.Group(result) != directive.GroupRetryGroup {
				return waveResult{Group: group, Directive: directive.Group(result), Err: err}
			}
			if err := s.cloneGroupForRetry(gCtx, group.GroupIdx); err != nil {
				stoppedErr := flow.NewFlowStoppedErr("", err.Error())
				stoppedErr.RetriesExhausted = true
				return waveResult{Group: group, Directive: directive.GroupStop, Err: stoppedErr}
			}
			updated, err := workflowactivities.AwaitPkgWorkflowsFlowGetFlowStepGroups(gCtx, flw.ID)
			if err != nil {
				return waveResult{Group: group, Err: err}
			}
			found := false
			for _, candidate := range updated {
				if candidate.GroupIdx == group.GroupIdx {
					group = candidate
					found = true
					break
				}
			}
			if !found {
				return waveResult{Group: group, Err: fmt.Errorf("retry group %d is missing", group.GroupIdx)}
			}
		}
	})
}

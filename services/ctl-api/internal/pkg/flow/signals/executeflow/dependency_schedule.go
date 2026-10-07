package executeflow

import (
	"fmt"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/flow/directive"
)

const componentConcurrency = 2

type groupResult struct {
	Group     app.WorkflowStepGroup
	Directive directive.Group
	Err       error
}

func dependencyBounds(groups []app.WorkflowStepGroup, pos int) (int, int) {
	start, end := pos, pos+1
	if groups[pos].DependsOn != nil {
		for start > 0 && groups[start-1].DependsOn != nil {
			start--
		}
		for end < len(groups) && groups[end].DependsOn != nil {
			end++
		}
	}
	return start, end
}

func groupOutcome(group app.WorkflowStepGroup, steps []app.WorkflowStep) directive.Group {
	var pending, failed, unanswered, retried, found, skipped bool
	for _, step := range steps {
		if step.WorkflowStepGroupID != group.ID {
			continue
		}
		if step.Retried {
			retried = true
			continue
		}
		found = true
		switch step.Status.Status {
		case app.StatusCancelled, app.WorkflowStepApprovalStatusApprovalDenied, app.WorkflowStepApprovalStatusApprovalExpired:
			return directive.GroupStop
		case app.StatusUserSkipped:
			skipped = true
			continue
		}
		if step.SkipOnFailure && directive.Step(step.ResultDirective) == directive.StepContinue && step.Status.Status == app.StatusError {
			continue
		}
		if step.Status.Status == app.StatusError || directive.Step(step.ResultDirective) == directive.StepAwaitRetry {
			failed = true
		}
		if step.Status.Status == app.AwaitingApproval && (step.Approval == nil || step.Approval.Response == nil) {
			unanswered = true
		}
		if !isStepTerminal(step.Status.Status) || step.Status.Status == app.StatusNotAttempted {
			pending = true
		}
	}
	resolved := !failed && (skipped || retried && pending)
	switch {
	case group.Status.Status == app.StatusCancelled:
		return directive.GroupStop
	case directive.Group(group.ResultDirective) == directive.GroupStop && !resolved:
		return directive.GroupStop
	case failed:
		return directive.GroupAwaitRetry
	case unanswered:
		return directive.GroupAwaitApproval
	case pending:
		return ""
	case skipped:
		return directive.GroupContinue
	case group.Status.Status == app.StatusFailedPendingRetry || group.Status.Status == app.StatusError:
		return directive.GroupAwaitRetry
	case !found:
		return directive.GroupStop
	default:
		return directive.GroupContinue
	}
}

func dependencySnapshot(groups []app.WorkflowStepGroup, steps []app.WorkflowStep) []groupResult {
	byGroup := make(map[string][]app.WorkflowStep, len(groups))
	for _, step := range steps {
		byGroup[step.WorkflowStepGroupID] = append(byGroup[step.WorkflowStepGroupID], step)
	}
	results := make([]groupResult, len(groups))
	for i, g := range groups {
		results[i] = groupResult{Group: g, Directive: groupOutcome(g, byGroup[g.ID])}
	}
	return results
}

func scheduleGroups(results []groupResult, active map[int]bool, capacity int) ([]int, groupResult) {
	ready := make([]int, 0, capacity)
	outcome := groupResult{Group: results[0].Group, Directive: directive.GroupContinue}
	satisfied := make(map[int]bool, len(results))
	blocked := false
	for i, r := range results {
		idx := r.Group.GroupIdx
		if _, seen := satisfied[idx]; seen {
			return nil, groupResult{Group: r.Group, Err: fmt.Errorf("duplicate group %d", idx)}
		}
		eligible := true
		for _, dep := range r.Group.DependsOn {
			ok, exists := satisfied[dep]
			if !exists {
				return nil, groupResult{Group: r.Group, Err: fmt.Errorf("group %d has missing or out-of-order prerequisite %d", idx, dep)}
			}
			eligible = eligible && ok
		}
		satisfied[idx] = false
		if active[i] {
			continue
		}
		if r.Err != nil && r.Directive != directive.GroupStop {
			return nil, r
		}
		switch r.Directive {
		case directive.GroupContinue, directive.GroupSkipGroup:
			satisfied[idx] = eligible
		case "":
			if eligible && len(ready)+len(active) < capacity {
				ready = append(ready, i)
			}
			blocked = true
		case directive.GroupAwaitRetry:
			if outcome.Directive != directive.GroupAwaitRetry {
				outcome = r
			}
		case directive.GroupAwaitApproval:
			if outcome.Directive != directive.GroupAwaitRetry && outcome.Directive != directive.GroupAwaitApproval {
				outcome = r
			}
		case directive.GroupStop:
			if outcome.Directive == directive.GroupContinue {
				outcome = r
			}
		default:
			return nil, groupResult{Group: r.Group, Err: fmt.Errorf("unknown component group directive %q", r.Directive)}
		}
	}
	if blocked && len(ready) == 0 && len(active) == 0 && outcome.Directive == directive.GroupContinue {
		outcome.Err = fmt.Errorf("no runnable component group")
	}
	return ready, outcome
}

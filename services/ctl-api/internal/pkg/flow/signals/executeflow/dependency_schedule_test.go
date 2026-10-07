package executeflow

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/testsuite"
	"go.temporal.io/sdk/workflow"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/flow/directive"
)

func TestGroupReadiness(t *testing.T) {
	for name, tc := range map[string]struct {
		status    app.Status
		steps     []app.WorkflowStep
		ready     bool
		directive directive.Group
	}{
		"pending":                              {steps: []app.WorkflowStep{{Status: app.CompositeStatus{Status: app.StatusPending}}}, ready: true},
		"successful sibling":                   {status: app.StatusSuccess, steps: []app.WorkflowStep{{Status: app.CompositeStatus{Status: app.StatusSuccess}}}, directive: directive.GroupContinue},
		"unanswered approval blocks apply":     {steps: []app.WorkflowStep{{Status: app.CompositeStatus{Status: app.AwaitingApproval}}, {Status: app.CompositeStatus{Status: app.StatusPending}}}, directive: directive.GroupAwaitApproval},
		"failure blocks pending apply":         {steps: []app.WorkflowStep{{Status: app.CompositeStatus{Status: app.StatusError}}, {Status: app.CompositeStatus{Status: app.StatusPending}}}, directive: directive.GroupAwaitRetry},
		"parked failure with no pending steps": {status: app.StatusFailedPendingRetry, directive: directive.GroupAwaitRetry},
		"retried failure does not block clone": {status: app.StatusFailedPendingRetry, steps: []app.WorkflowStep{{Retried: true, Status: app.CompositeStatus{Status: app.StatusError}}, {Status: app.CompositeStatus{Status: app.StatusPending}}}, ready: true},
		"noop":                                 {steps: []app.WorkflowStep{{Status: app.CompositeStatus{Status: app.StatusAutoSkipped}}}, directive: directive.GroupContinue},
	} {
		t.Run(name, func(t *testing.T) {
			for i := range tc.steps {
				tc.steps[i].WorkflowStepGroupID = "group"
			}
			d := groupOutcome(app.WorkflowStepGroup{ID: "group", Status: app.CompositeStatus{Status: tc.status}}, tc.steps)
			require.Equal(t, tc.ready, d == "")
			require.Equal(t, tc.directive, d)
		})
	}
}

func TestDependencyBounds(t *testing.T) {
	groups := []app.WorkflowStepGroup{{}, {DependsOn: []int{}}, {DependsOn: []int{1}}, {}, {DependsOn: []int{}}, {DependsOn: []int{4}}}
	for name, tc := range map[string]struct{ pos, start, end int }{
		"serial": {0, 0, 1}, "first sibling": {1, 1, 3}, "resume second sibling": {2, 1, 3},
		"barrier": {3, 3, 4}, "later wave": {5, 4, 6},
	} {
		t.Run(name, func(t *testing.T) {
			start, end := dependencyBounds(groups, tc.pos)
			require.Equal(t, tc.start, start)
			require.Equal(t, tc.end, end)
		})
	}
}

type scheduleTestOutcome struct {
	Started   []int
	Finished  []int
	Peak      int
	Directive directive.Group
}

func TestDependencyExecution(t *testing.T) {
	for name, tc := range map[string]struct {
		directives []directive.Group
		cancel     bool
		want       directive.Group
		starts     int
	}{
		"bounded overlap":                       {directives: []directive.Group{directive.GroupContinue, directive.GroupContinue, directive.GroupContinue, directive.GroupContinue}, want: directive.GroupContinue, starts: 4},
		"approval waits for siblings":           {directives: []directive.Group{directive.GroupAwaitApproval, directive.GroupContinue, directive.GroupContinue}, want: directive.GroupAwaitApproval, starts: 3},
		"failure waits for siblings":            {directives: []directive.Group{directive.GroupAwaitRetry, directive.GroupContinue, directive.GroupContinue}, want: directive.GroupAwaitRetry, starts: 3},
		"stop isolates the failed branch":       {directives: []directive.Group{directive.GroupStop, directive.GroupContinue, directive.GroupContinue, directive.GroupContinue}, want: directive.GroupStop, starts: 3},
		"cancellation prevents new dispatch":    {directives: []directive.Group{directive.GroupContinue, directive.GroupContinue, directive.GroupContinue}, cancel: true, want: directive.GroupStop, starts: 2},
		"unrelated approval remains actionable": {directives: []directive.Group{directive.GroupAwaitApproval, directive.GroupStop}, want: directive.GroupAwaitApproval, starts: 2},
	} {
		t.Run(name, func(t *testing.T) {
			var suite testsuite.WorkflowTestSuite
			env := suite.NewTestWorkflowEnvironment()
			env.ExecuteWorkflow(func(ctx workflow.Context) (scheduleTestOutcome, error) {
				s := &Signal{}
				groups := make([]groupResult, len(tc.directives))
				for i := range groups {
					groups[i].Group = app.WorkflowStepGroup{ID: fmt.Sprintf("g-%d", i), GroupIdx: i, DependsOn: []int{}}
					if i >= 2 {
						groups[i].Group.DependsOn = []int{1}
					}
					if i == 3 {
						groups[i].Group.DependsOn = []int{0}
					}
				}
				out := scheduleTestOutcome{}
				active := 0
				result := s.runDependencies(ctx, groups, func(gCtx workflow.Context, group app.WorkflowStepGroup) groupResult {
					out.Started = append(out.Started, group.GroupIdx)
					active++
					out.Peak = max(out.Peak, active)
					if group.GroupIdx < 2 {
						if err := workflow.Await(gCtx, func() bool { return len(out.Started) >= 2 }); err != nil {
							return groupResult{Group: group, Err: err}
						}
					}
					if err := workflow.Sleep(gCtx, time.Duration(group.GroupIdx+1)*time.Second); err != nil {
						return groupResult{Group: group, Err: err}
					}
					if tc.cancel {
						s.intent = cancelIntent
					}
					active--
					out.Finished = append(out.Finished, group.GroupIdx)
					return groupResult{Group: group, Directive: tc.directives[group.GroupIdx]}
				})
				out.Directive = result.Directive
				return out, result.Err
			})
			require.NoError(t, env.GetWorkflowError())
			var out scheduleTestOutcome
			require.NoError(t, env.GetWorkflowResult(&out))
			require.Equal(t, componentConcurrency, out.Peak)
			require.Len(t, out.Started, tc.starts)
			require.Len(t, out.Finished, tc.starts)
			if tc.want == directive.GroupStop && !tc.cancel {
				require.ElementsMatch(t, []int{0, 1, 2}, out.Started)
			}
			require.Equal(t, tc.want, out.Directive)
		})
	}
}

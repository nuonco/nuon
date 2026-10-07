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

func TestWaveGroupReadiness(t *testing.T) {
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
			ready, d := waveGroupReady(app.WorkflowStepGroup{ID: "group", Status: app.CompositeStatus{Status: tc.status}}, tc.steps)
			require.Equal(t, tc.ready, ready)
			require.Equal(t, tc.directive, d)
		})
	}
}

func TestWaveBounds(t *testing.T) {
	groups := []app.WorkflowStepGroup{{}, {ExecutionWave: 1}, {ExecutionWave: 1}, {}, {ExecutionWave: 2}, {ExecutionWave: 2}}
	for name, tc := range map[string]struct{ pos, start, end int }{
		"serial": {0, 0, 1}, "first sibling": {1, 1, 3}, "resume second sibling": {2, 1, 3},
		"barrier": {3, 3, 4}, "later wave": {5, 4, 6},
	} {
		t.Run(name, func(t *testing.T) {
			start, end := waveBounds(groups, tc.pos)
			require.Equal(t, tc.start, start)
			require.Equal(t, tc.end, end)
		})
	}
}

type waveTestOutcome struct {
	Started      []int
	Finished     []int
	Peak         int
	Undispatched int
	Directive    directive.Group
}

func TestWaveExecution(t *testing.T) {
	for name, tc := range map[string]struct {
		directives []directive.Group
		cancel     bool
		want       directive.Group
		starts     int
	}{
		"bounded overlap":                    {directives: []directive.Group{directive.GroupContinue, directive.GroupContinue, directive.GroupContinue, directive.GroupContinue}, want: directive.GroupContinue, starts: 4},
		"approval waits for siblings":        {directives: []directive.Group{directive.GroupAwaitApproval, directive.GroupContinue, directive.GroupContinue}, want: directive.GroupAwaitApproval, starts: 3},
		"failure waits for siblings":         {directives: []directive.Group{directive.GroupAwaitRetry, directive.GroupContinue, directive.GroupContinue}, want: directive.GroupAwaitRetry, starts: 3},
		"stop prevents new dispatch":         {directives: []directive.Group{directive.GroupStop, directive.GroupContinue, directive.GroupContinue}, want: directive.GroupStop, starts: 2},
		"cancellation prevents new dispatch": {directives: []directive.Group{directive.GroupContinue, directive.GroupContinue, directive.GroupContinue}, cancel: true, want: directive.GroupStop, starts: 2},
		"stop dominates approval":            {directives: []directive.Group{directive.GroupAwaitApproval, directive.GroupStop}, want: directive.GroupStop, starts: 2},
	} {
		t.Run(name, func(t *testing.T) {
			var suite testsuite.WorkflowTestSuite
			env := suite.NewTestWorkflowEnvironment()
			env.ExecuteWorkflow(func(ctx workflow.Context) (waveTestOutcome, error) {
				s := &Signal{}
				groups := make([]app.WorkflowStepGroup, len(tc.directives))
				for i := range groups {
					groups[i] = app.WorkflowStepGroup{ID: fmt.Sprintf("g-%d", i), GroupIdx: i, ExecutionWave: 1}
				}
				out := waveTestOutcome{}
				active := 0
				result := s.runWave(ctx, groups, func(gCtx workflow.Context, group app.WorkflowStepGroup) waveResult {
					out.Started = append(out.Started, group.GroupIdx)
					active++
					out.Peak = max(out.Peak, active)
					if group.GroupIdx < 2 {
						if err := workflow.Await(gCtx, func() bool { return len(out.Started) >= 2 }); err != nil {
							return waveResult{Group: group, Err: err}
						}
					}
					if err := workflow.Sleep(gCtx, time.Duration(group.GroupIdx+1)*time.Second); err != nil {
						return waveResult{Group: group, Err: err}
					}
					if tc.cancel {
						s.cancelRequested = true
					}
					active--
					out.Finished = append(out.Finished, group.GroupIdx)
					return waveResult{Group: group, Directive: tc.directives[group.GroupIdx]}
				})
				out.Directive = result.Directive
				out.Undispatched = len(result.Undispatched)
				return out, result.Err
			})
			require.NoError(t, env.GetWorkflowError())
			var out waveTestOutcome
			require.NoError(t, env.GetWorkflowResult(&out))
			require.Equal(t, componentWaveConcurrency, out.Peak)
			require.Len(t, out.Started, tc.starts)
			require.Len(t, out.Finished, tc.starts)
			require.Equal(t, len(tc.directives)-tc.starts, out.Undispatched)
			require.Equal(t, tc.want, out.Directive)
		})
	}
}

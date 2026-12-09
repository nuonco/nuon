package testworker

import (
	"fmt"
	"time"

	"go.temporal.io/sdk/workflow"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/catalog"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/signal"
	activities "github.com/nuonco/nuon/services/ctl-api/internal/pkg/workflows/workflow/activities"
)

func init() {
	catalog.Register(SuccessSignalType, func() signal.Signal { return &SuccessSignal{} })
	catalog.Register(FailSignalType, func() signal.Signal { return &FailSignal{} })
	catalog.Register(SlowSignalType, func() signal.Signal { return &SlowSignal{} })
	catalog.Register(AutoRetrySignalType, func() signal.Signal { return &AutoRetrySignal{} })
	catalog.Register(RetryGroupSignalType, func() signal.Signal { return &RetryGroupSignal{} })
	catalog.Register(CountdownSignalType, func() signal.Signal { return &CountdownSignal{} })
	catalog.Register(CountdownGroupSignalType, func() signal.Signal { return &CountdownGroupSignal{} })
}

// --- SuccessSignal: completes immediately ---

const SuccessSignalType signal.SignalType = "test-flow-success"

type SuccessSignal struct{}

func (s *SuccessSignal) Type() signal.SignalType         { return SuccessSignalType }
func (s *SuccessSignal) Validate(workflow.Context) error { return nil }
func (s *SuccessSignal) Execute(workflow.Context) error  { return nil }
func (s *SuccessSignal) SleepAfter() time.Duration       { return 250 * time.Millisecond }

// --- FailSignal: always fails ---

const FailSignalType signal.SignalType = "test-flow-fail"

type FailSignal struct {
	Reason string `json:"reason"`
}

func (s *FailSignal) Type() signal.SignalType         { return FailSignalType }
func (s *FailSignal) Validate(workflow.Context) error { return nil }
func (s *FailSignal) Execute(workflow.Context) error  { return fmt.Errorf("test failure: %s", s.Reason) }
func (s *FailSignal) SleepAfter() time.Duration       { return 250 * time.Millisecond }

// --- SlowSignal: blocks until cancelled ---

const DelaySignalType signal.SignalType = "test-flow-delay"

type DelaySignal struct {
	Duration time.Duration `json:"duration,omitempty"`
}

func init() {
	catalog.Register(DelaySignalType, func() signal.Signal { return &DelaySignal{} })
}

func (s *DelaySignal) Type() signal.SignalType         { return DelaySignalType }
func (s *DelaySignal) Validate(workflow.Context) error { return nil }
func (s *DelaySignal) Execute(ctx workflow.Context) error {
	d := s.Duration
	if d <= 0 {
		d = 4 * time.Second
	}
	return workflow.Sleep(ctx, d)
}
func (s *DelaySignal) SleepAfter() time.Duration { return 250 * time.Millisecond }

const SlowSignalType signal.SignalType = "test-flow-slow"

type SlowSignal struct{}

func (s *SlowSignal) Type() signal.SignalType         { return SlowSignalType }
func (s *SlowSignal) Validate(workflow.Context) error { return nil }
func (s *SlowSignal) Execute(ctx workflow.Context) error {
	return workflow.Sleep(ctx, 10*time.Minute)
}

var _ signal.SignalWithCancel = (*SlowSignal)(nil)

func (s *SlowSignal) Cancel(workflow.Context) error { return nil }
func (s *SlowSignal) SleepAfter() time.Duration     { return 250 * time.Millisecond }

// --- AutoRetrySignal: fails with auto-retry enabled, always fails ---

const AutoRetrySignalType signal.SignalType = "test-flow-auto-retry"

type AutoRetrySignal struct {
	FailUntilRetryIndex int `json:"fail_until_retry_index"`
}

func (s *AutoRetrySignal) Type() signal.SignalType         { return AutoRetrySignalType }
func (s *AutoRetrySignal) Validate(workflow.Context) error { return nil }
func (s *AutoRetrySignal) Execute(workflow.Context) error {
	return fmt.Errorf("auto-retry test failure")
}
func (s *AutoRetrySignal) AutoRetry() bool           { return true }
func (s *AutoRetrySignal) MaxRetries() int           { return 3 }
func (s *AutoRetrySignal) SleepAfter() time.Duration { return 250 * time.Millisecond }

var _ signal.SignalWithAutoRetry = (*AutoRetrySignal)(nil)
var _ signal.SignalWithMaxRetries = (*AutoRetrySignal)(nil)

// --- RetryGroupSignal: fails and requests group retry ---

const RetryGroupSignalType signal.SignalType = "test-flow-retry-group"

type RetryGroupSignal struct{}

func (s *RetryGroupSignal) Type() signal.SignalType         { return RetryGroupSignalType }
func (s *RetryGroupSignal) Validate(workflow.Context) error { return nil }
func (s *RetryGroupSignal) Execute(workflow.Context) error {
	return fmt.Errorf("retry-group test failure")
}
func (s *RetryGroupSignal) AutoRetry() bool           { return true }
func (s *RetryGroupSignal) RetryGroup() bool          { return true }
func (s *RetryGroupSignal) MaxRetries() int           { return 2 }
func (s *RetryGroupSignal) SleepAfter() time.Duration { return 250 * time.Millisecond }

var _ signal.SignalWithAutoRetry = (*RetryGroupSignal)(nil)
var _ signal.SignalWithRetryGroup = (*RetryGroupSignal)(nil)
var _ signal.SignalWithMaxRetries = (*RetryGroupSignal)(nil)

// --- CountdownSignal: fails N times then succeeds ---
// Uses SignalWithStepContext + GetFlowStep activity to read the step's
// RetryIndex from DB, then succeeds when RetryIndex >= SucceedAtRetry.

const CountdownSignalType signal.SignalType = "test-flow-countdown"

type CountdownSignal struct {
	SucceedAtRetry int    `json:"succeed_at_retry"`
	StepID         string `json:"step_id,omitempty"`
	FlowID         string `json:"flow_id,omitempty"`
}

func (s *CountdownSignal) Type() signal.SignalType         { return CountdownSignalType }
func (s *CountdownSignal) Validate(workflow.Context) error { return nil }
func (s *CountdownSignal) AutoRetry() bool                 { return true }
func (s *CountdownSignal) MaxRetries() int                 { return s.SucceedAtRetry + 2 }
func (s *CountdownSignal) SetStepContext(stepID, flowID string) {
	s.StepID = stepID
	s.FlowID = flowID
}

func (s *CountdownSignal) Execute(ctx workflow.Context) error {
	if s.StepID == "" {
		return fmt.Errorf("countdown signal: no step context")
	}

	// Look up the step from DB to check its RetryIndex.
	step, err := activities.AwaitPkgWorkflowsFlowGetFlowsStepByFlowStepID(ctx, s.StepID)
	if err != nil {
		return fmt.Errorf("countdown signal: unable to get step: %w", err)
	}

	if step.RetryIndex >= s.SucceedAtRetry {
		return nil // success
	}
	return fmt.Errorf("countdown signal: retry %d < target %d", step.RetryIndex, s.SucceedAtRetry)
}

func (s *CountdownSignal) SleepAfter() time.Duration { return 250 * time.Millisecond }

var _ signal.SignalWithAutoRetry = (*CountdownSignal)(nil)
var _ signal.SignalWithMaxRetries = (*CountdownSignal)(nil)
var _ signal.SignalWithStepContext = (*CountdownSignal)(nil)

// --- CountdownGroupSignal: like CountdownSignal but requests group retry ---

const CountdownGroupSignalType signal.SignalType = "test-flow-countdown-group"

type CountdownGroupSignal struct {
	SucceedAtRetry int    `json:"succeed_at_retry"`
	StepID         string `json:"step_id,omitempty"`
	FlowID         string `json:"flow_id,omitempty"`
}

func (s *CountdownGroupSignal) Type() signal.SignalType         { return CountdownGroupSignalType }
func (s *CountdownGroupSignal) Validate(workflow.Context) error { return nil }
func (s *CountdownGroupSignal) AutoRetry() bool                 { return true }
func (s *CountdownGroupSignal) RetryGroup() bool                { return true }
func (s *CountdownGroupSignal) MaxRetries() int                 { return s.SucceedAtRetry + 2 }
func (s *CountdownGroupSignal) SetStepContext(stepID, flowID string) {
	s.StepID = stepID
	s.FlowID = flowID
}

func (s *CountdownGroupSignal) Execute(ctx workflow.Context) error {
	if s.StepID == "" {
		return fmt.Errorf("countdown-group signal: no step context")
	}

	step, err := activities.AwaitPkgWorkflowsFlowGetFlowsStepByFlowStepID(ctx, s.StepID)
	if err != nil {
		return fmt.Errorf("countdown-group signal: unable to get step: %w", err)
	}

	if step.RetryIndex >= s.SucceedAtRetry {
		return nil
	}
	return fmt.Errorf("countdown-group signal: retry %d < target %d", step.RetryIndex, s.SucceedAtRetry)
}

func (s *CountdownGroupSignal) SleepAfter() time.Duration { return 250 * time.Millisecond }

var _ signal.SignalWithAutoRetry = (*CountdownGroupSignal)(nil)
var _ signal.SignalWithRetryGroup = (*CountdownGroupSignal)(nil)
var _ signal.SignalWithMaxRetries = (*CountdownGroupSignal)(nil)
var _ signal.SignalWithStepContext = (*CountdownGroupSignal)(nil)

// --- PlanApplyFailSignal: "apply" signal that always fails and requests group retry.
// Implements CloneSteps to return both a plan (SuccessSignal) and apply (self) step
// when retried, simulating a plan+apply retry pattern.

const PlanApplyFailSignalType signal.SignalType = "test-flow-plan-apply-fail"

type PlanApplyFailSignal struct{}

func init() {
	catalog.Register(PlanApplyFailSignalType, func() signal.Signal { return &PlanApplyFailSignal{} })
}

func (s *PlanApplyFailSignal) Type() signal.SignalType         { return PlanApplyFailSignalType }
func (s *PlanApplyFailSignal) Validate(workflow.Context) error { return nil }
func (s *PlanApplyFailSignal) Execute(workflow.Context) error {
	return fmt.Errorf("plan-apply-fail: apply failed")
}
func (s *PlanApplyFailSignal) AutoRetry() bool           { return true }
func (s *PlanApplyFailSignal) RetryGroup() bool          { return true }
func (s *PlanApplyFailSignal) MaxRetries() int           { return 2 }
func (s *PlanApplyFailSignal) SleepAfter() time.Duration { return 250 * time.Millisecond }

func (s *PlanApplyFailSignal) Clone(_ workflow.Context, originalStepName string) ([]signal.CloneStepDef, error) {
	return []signal.CloneStepDef{
		{
			Name:          originalStepName + "-plan",
			Signal:        &SuccessSignal{},
			ExecutionType: "system",
		},
		{
			Name:          originalStepName + "-apply",
			Signal:        &PlanApplyFailSignal{},
			ExecutionType: "system",
		},
	}, nil
}

var _ signal.SignalWithAutoRetry = (*PlanApplyFailSignal)(nil)
var _ signal.SignalWithRetryGroup = (*PlanApplyFailSignal)(nil)
var _ signal.SignalWithMaxRetries = (*PlanApplyFailSignal)(nil)
var _ signal.SignalWithCloneSteps = (*PlanApplyFailSignal)(nil)

const ManualRetryGroupCountdownSignalType signal.SignalType = "test-flow-manual-retry-group-countdown"

type ManualRetryGroupCountdownSignal struct {
	StepID          string `json:"step_id,omitempty"`
	FlowID          string `json:"flow_id,omitempty"`
	GroupRetryCount int    `json:"-"`
}

func init() {
	catalog.Register(ManualRetryGroupCountdownSignalType, func() signal.Signal { return &ManualRetryGroupCountdownSignal{} })
}

func (s *ManualRetryGroupCountdownSignal) Type() signal.SignalType {
	return ManualRetryGroupCountdownSignalType
}
func (s *ManualRetryGroupCountdownSignal) Validate(workflow.Context) error { return nil }
func (s *ManualRetryGroupCountdownSignal) AutoRetry() bool                 { return true }
func (s *ManualRetryGroupCountdownSignal) RetryGroup() bool                { return true }
func (s *ManualRetryGroupCountdownSignal) MaxRetries() int                 { return 2 }
func (s *ManualRetryGroupCountdownSignal) MaxAutoRetries(workflow.Context) int {
	return 0
}
func (s *ManualRetryGroupCountdownSignal) SleepAfter() time.Duration { return 250 * time.Millisecond }
func (s *ManualRetryGroupCountdownSignal) SetStepContext(stepID, flowID string) {
	s.StepID = stepID
	s.FlowID = flowID
}
func (s *ManualRetryGroupCountdownSignal) SetRetryCount(retryIndex, groupRetryIndex int) {
	s.GroupRetryCount = groupRetryIndex
}

func (s *ManualRetryGroupCountdownSignal) Execute(ctx workflow.Context) error {
	step, err := activities.AwaitPkgWorkflowsFlowGetFlowsStepByFlowStepID(ctx, s.StepID)
	if err != nil {
		return fmt.Errorf("manual-retry-group-countdown: unable to get step: %w", err)
	}
	if step.GroupRetryIdx >= 1 {
		return nil // success on manual retry
	}
	return fmt.Errorf("manual-retry-group-countdown: group retry %d < 1", step.GroupRetryIdx)
}

var _ signal.SignalWithAutoRetry = (*ManualRetryGroupCountdownSignal)(nil)
var _ signal.SignalWithRetryGroup = (*ManualRetryGroupCountdownSignal)(nil)
var _ signal.SignalWithMaxRetries = (*ManualRetryGroupCountdownSignal)(nil)
var _ signal.SignalWithMaxAutoRetries = (*ManualRetryGroupCountdownSignal)(nil)
var _ signal.SignalWithStepContext = (*ManualRetryGroupCountdownSignal)(nil)
var _ signal.SignalWithRetryCount = (*ManualRetryGroupCountdownSignal)(nil)

// --- ManualRetryGroupCountdownSignal: group-retry signal with no auto budget,
// succeeds on the first manual retry (GroupRetryIdx >= 1) ---

// --- AutoRetryBudgetSignal: group-retry signal with a limited auto budget
// (MaxAutoRetries=1 < MaxRetries=2). The first failure consumes the auto
// budget and clones the group; the second failure parks for a manual retry.
// The manual retry clones the group again, so a workflow using this signal
// passes through three generations, and the signal succeeds only on
// GroupRetryIdx >= 2 -- proving the manual retry path after auto exhaustion. ---

const AutoRetryBudgetSignalType signal.SignalType = "test-flow-auto-retry-budget"

type AutoRetryBudgetSignal struct {
	StepID string `json:"step_id,omitempty"`
	FlowID string `json:"flow_id,omitempty"`
}

func init() {
	catalog.Register(AutoRetryBudgetSignalType, func() signal.Signal { return &AutoRetryBudgetSignal{} })
}

func (s *AutoRetryBudgetSignal) Type() signal.SignalType         { return AutoRetryBudgetSignalType }
func (s *AutoRetryBudgetSignal) Validate(workflow.Context) error { return nil }
func (s *AutoRetryBudgetSignal) AutoRetry() bool                 { return true }
func (s *AutoRetryBudgetSignal) RetryGroup() bool                { return true }
func (s *AutoRetryBudgetSignal) MaxRetries() int                 { return 2 }
func (s *AutoRetryBudgetSignal) MaxAutoRetries(workflow.Context) int {
	return 1
}
func (s *AutoRetryBudgetSignal) SleepAfter() time.Duration { return 250 * time.Millisecond }
func (s *AutoRetryBudgetSignal) SetStepContext(stepID, flowID string) {
	s.StepID = stepID
	s.FlowID = flowID
}

func (s *AutoRetryBudgetSignal) Execute(ctx workflow.Context) error {
	step, err := activities.AwaitPkgWorkflowsFlowGetFlowsStepByFlowStepID(ctx, s.StepID)
	if err != nil {
		return fmt.Errorf("auto-retry-budget: unable to get step: %w", err)
	}
	if step.GroupRetryIdx >= 2 {
		return nil // success on the manual retry
	}
	return fmt.Errorf("auto-retry-budget: group retry %d < 2", step.GroupRetryIdx)
}

var _ signal.SignalWithAutoRetry = (*AutoRetryBudgetSignal)(nil)
var _ signal.SignalWithRetryGroup = (*AutoRetryBudgetSignal)(nil)
var _ signal.SignalWithMaxRetries = (*AutoRetryBudgetSignal)(nil)
var _ signal.SignalWithMaxAutoRetries = (*AutoRetryBudgetSignal)(nil)
var _ signal.SignalWithStepContext = (*AutoRetryBudgetSignal)(nil)

const CancellableTestSignalType signal.SignalType = "test-flow-cancellable"

type CancellableTestSignal struct{}

func init() {
	catalog.Register(CancellableTestSignalType, func() signal.Signal { return &CancellableTestSignal{} })
}

func (s *CancellableTestSignal) Type() signal.SignalType         { return CancellableTestSignalType }
func (s *CancellableTestSignal) Validate(workflow.Context) error { return nil }

func (s *CancellableTestSignal) Execute(ctx workflow.Context) error {
	// Block forever until the context is cancelled
	return workflow.Await(ctx, func() bool {
		return ctx.Err() != nil
	})
}

func (s *CancellableTestSignal) Cancel(workflow.Context) error { return nil }
func (s *CancellableTestSignal) SleepAfter() time.Duration     { return 250 * time.Millisecond }

var _ signal.Signal = (*CancellableTestSignal)(nil)
var _ signal.SignalWithCancel = (*CancellableTestSignal)(nil)

// ApprovalInnerSignal implements no optional check interfaces so every pre-approval check passes and the step parks awaiting approval.

const ApprovalInnerSignalType signal.SignalType = "test-flow-approval-inner"

type ApprovalInnerSignal struct{}

func init() {
	catalog.Register(ApprovalInnerSignalType, func() signal.Signal { return &ApprovalInnerSignal{} })
}

func (s *ApprovalInnerSignal) Type() signal.SignalType         { return ApprovalInnerSignalType }
func (s *ApprovalInnerSignal) Validate(workflow.Context) error { return nil }
func (s *ApprovalInnerSignal) Execute(workflow.Context) error  { return nil }
func (s *ApprovalInnerSignal) SleepAfter() time.Duration       { return 250 * time.Millisecond }

// SkipGroupApprovalSignal makes deny-skip-current skip the whole group instead of just the step.

const SkipGroupApprovalSignalType signal.SignalType = "test-flow-skipgroup-approval"

type SkipGroupApprovalSignal struct{}

func init() {
	catalog.Register(SkipGroupApprovalSignalType, func() signal.Signal { return &SkipGroupApprovalSignal{} })
}

func (s *SkipGroupApprovalSignal) Type() signal.SignalType         { return SkipGroupApprovalSignalType }
func (s *SkipGroupApprovalSignal) Validate(workflow.Context) error { return nil }
func (s *SkipGroupApprovalSignal) Execute(workflow.Context) error  { return nil }
func (s *SkipGroupApprovalSignal) SkipGroup() bool                 { return true }
func (s *SkipGroupApprovalSignal) SleepAfter() time.Duration       { return 250 * time.Millisecond }

var _ signal.SignalWithSkipGroup = (*SkipGroupApprovalSignal)(nil)

// PolicyEvalApprovalSignal opts into the policy pre-approval check.

const PolicyEvalApprovalSignalType signal.SignalType = "test-flow-policy-eval-approval"

type PolicyEvalApprovalSignal struct{}

func init() {
	catalog.Register(PolicyEvalApprovalSignalType, func() signal.Signal { return &PolicyEvalApprovalSignal{} })
}

func (s *PolicyEvalApprovalSignal) Type() signal.SignalType         { return PolicyEvalApprovalSignalType }
func (s *PolicyEvalApprovalSignal) Validate(workflow.Context) error { return nil }
func (s *PolicyEvalApprovalSignal) Execute(workflow.Context) error  { return nil }
func (s *PolicyEvalApprovalSignal) RequiresPolicyEvaluation() bool  { return true }
func (s *PolicyEvalApprovalSignal) SleepAfter() time.Duration       { return 250 * time.Millisecond }

var _ signal.SignalWithPolicyEvaluation = (*PolicyEvalApprovalSignal)(nil)

// SkippableFailSignal always fails; AutoRetry with MaxRetries 0 exhausts the budget on first failure so SkipOnFailure decides continue vs stop.

const SkippableFailSignalType signal.SignalType = "test-flow-skippable-fail"

type SkippableFailSignal struct{}

func init() {
	catalog.Register(SkippableFailSignalType, func() signal.Signal { return &SkippableFailSignal{} })
}

func (s *SkippableFailSignal) Type() signal.SignalType         { return SkippableFailSignalType }
func (s *SkippableFailSignal) Validate(workflow.Context) error { return nil }
func (s *SkippableFailSignal) Execute(workflow.Context) error {
	return fmt.Errorf("skippable-fail: permanent failure")
}
func (s *SkippableFailSignal) AutoRetry() bool           { return true }
func (s *SkippableFailSignal) MaxRetries() int           { return 0 }
func (s *SkippableFailSignal) SleepAfter() time.Duration { return 250 * time.Millisecond }

var _ signal.SignalWithAutoRetry = (*SkippableFailSignal)(nil)
var _ signal.SignalWithMaxRetries = (*SkippableFailSignal)(nil)

// ManualRetrySignal fails until manually retried (no auto budget), then succeeds on the clone.

const ManualRetrySignalType signal.SignalType = "test-flow-manual-retry"

type ManualRetrySignal struct {
	StepID string `json:"step_id,omitempty"`
	FlowID string `json:"flow_id,omitempty"`
}

func init() {
	catalog.Register(ManualRetrySignalType, func() signal.Signal { return &ManualRetrySignal{} })
}

func (s *ManualRetrySignal) Type() signal.SignalType         { return ManualRetrySignalType }
func (s *ManualRetrySignal) Validate(workflow.Context) error { return nil }
func (s *ManualRetrySignal) AutoRetry() bool                 { return true }
func (s *ManualRetrySignal) MaxRetries() int                 { return 2 }
func (s *ManualRetrySignal) MaxAutoRetries(workflow.Context) int {
	return 0
}
func (s *ManualRetrySignal) SetStepContext(stepID, flowID string) {
	s.StepID = stepID
	s.FlowID = flowID
}
func (s *ManualRetrySignal) Execute(ctx workflow.Context) error {
	step, err := activities.AwaitPkgWorkflowsFlowGetFlowsStepByFlowStepID(ctx, s.StepID)
	if err != nil {
		return fmt.Errorf("manual retry signal: unable to get step: %w", err)
	}
	if step.RetryIndex > 0 {
		return nil
	}
	return fmt.Errorf("manual retry signal: waiting for manual retry")
}
func (s *ManualRetrySignal) SleepAfter() time.Duration { return 250 * time.Millisecond }

var _ signal.SignalWithAutoRetry = (*ManualRetrySignal)(nil)
var _ signal.SignalWithMaxRetries = (*ManualRetrySignal)(nil)
var _ signal.SignalWithMaxAutoRetries = (*ManualRetrySignal)(nil)
var _ signal.SignalWithStepContext = (*ManualRetrySignal)(nil)

// ManualRetryThenBlockSignal fails until manually retried, then blocks until cancelled so tests can observe mid-retry status.

const ManualRetryThenBlockSignalType signal.SignalType = "test-flow-manual-retry-then-block"

type ManualRetryThenBlockSignal struct {
	StepID string `json:"step_id,omitempty"`
	FlowID string `json:"flow_id,omitempty"`
}

func init() {
	catalog.Register(ManualRetryThenBlockSignalType, func() signal.Signal { return &ManualRetryThenBlockSignal{} })
}

func (s *ManualRetryThenBlockSignal) Type() signal.SignalType         { return ManualRetryThenBlockSignalType }
func (s *ManualRetryThenBlockSignal) Validate(workflow.Context) error { return nil }
func (s *ManualRetryThenBlockSignal) AutoRetry() bool                 { return true }
func (s *ManualRetryThenBlockSignal) MaxRetries() int                 { return 2 }
func (s *ManualRetryThenBlockSignal) MaxAutoRetries(workflow.Context) int {
	return 0
}
func (s *ManualRetryThenBlockSignal) SetStepContext(stepID, flowID string) {
	s.StepID = stepID
	s.FlowID = flowID
}
func (s *ManualRetryThenBlockSignal) Execute(ctx workflow.Context) error {
	step, err := activities.AwaitPkgWorkflowsFlowGetFlowsStepByFlowStepID(ctx, s.StepID)
	if err != nil {
		return fmt.Errorf("manual-retry-then-block: unable to get step: %w", err)
	}
	if step.RetryIndex > 0 {
		return workflow.Await(ctx, func() bool { return ctx.Err() != nil })
	}
	return fmt.Errorf("manual-retry-then-block: waiting for manual retry")
}
func (s *ManualRetryThenBlockSignal) Cancel(workflow.Context) error { return nil }
func (s *ManualRetryThenBlockSignal) SleepAfter() time.Duration     { return 250 * time.Millisecond }

var _ signal.SignalWithAutoRetry = (*ManualRetryThenBlockSignal)(nil)
var _ signal.SignalWithMaxRetries = (*ManualRetryThenBlockSignal)(nil)
var _ signal.SignalWithMaxAutoRetries = (*ManualRetryThenBlockSignal)(nil)
var _ signal.SignalWithStepContext = (*ManualRetryThenBlockSignal)(nil)
var _ signal.SignalWithCancel = (*ManualRetryThenBlockSignal)(nil)

// DelayedCloneManualRetrySignal fails until manually retried; its Clone sleeps so tests can observe the resident flow while a retry clone is in flight.

const DelayedCloneManualRetrySignalType signal.SignalType = "test-flow-delayed-clone-manual-retry"

type DelayedCloneManualRetrySignal struct{}

func init() {
	catalog.Register(DelayedCloneManualRetrySignalType, func() signal.Signal { return &DelayedCloneManualRetrySignal{} })
}

func (s *DelayedCloneManualRetrySignal) Type() signal.SignalType {
	return DelayedCloneManualRetrySignalType
}
func (s *DelayedCloneManualRetrySignal) Validate(workflow.Context) error {
	return nil
}
func (s *DelayedCloneManualRetrySignal) Execute(workflow.Context) error {
	return fmt.Errorf("delayed clone manual retry: waiting for manual retry")
}
func (s *DelayedCloneManualRetrySignal) AutoRetry() bool { return true }
func (s *DelayedCloneManualRetrySignal) MaxRetries() int { return 2 }
func (s *DelayedCloneManualRetrySignal) MaxAutoRetries(workflow.Context) int {
	return 0
}
func (s *DelayedCloneManualRetrySignal) Clone(ctx workflow.Context, name string) ([]signal.CloneStepDef, error) {
	if err := workflow.Sleep(ctx, 5*time.Second); err != nil {
		return nil, err
	}
	return []signal.CloneStepDef{{Name: name, Signal: &SuccessSignal{}}}, nil
}
func (s *DelayedCloneManualRetrySignal) SleepAfter() time.Duration { return 250 * time.Millisecond }

var _ signal.SignalWithAutoRetry = (*DelayedCloneManualRetrySignal)(nil)
var _ signal.SignalWithMaxRetries = (*DelayedCloneManualRetrySignal)(nil)
var _ signal.SignalWithMaxAutoRetries = (*DelayedCloneManualRetrySignal)(nil)
var _ signal.SignalWithCloneSteps = (*DelayedCloneManualRetrySignal)(nil)

const (
	RetryWithoutTargetSignalType      signal.SignalType = "test-flow-retry-without-target"
	GroupRetryWithoutTargetSignalType signal.SignalType = "test-flow-group-retry-without-target"
)

type RetryWithoutTargetSignal struct {
	TargetStepID string `json:"target_step_id,omitempty"`
}

type GroupRetryWithoutTargetSignal struct {
	RetryWithoutTargetSignal
}

func init() {
	catalog.Register(RetryWithoutTargetSignalType, func() signal.Signal { return &RetryWithoutTargetSignal{} })
	catalog.Register(GroupRetryWithoutTargetSignalType, func() signal.Signal { return &GroupRetryWithoutTargetSignal{} })
}

func (s *RetryWithoutTargetSignal) Type() signal.SignalType         { return RetryWithoutTargetSignalType }
func (s *RetryWithoutTargetSignal) Validate(workflow.Context) error { return nil }
func (s *RetryWithoutTargetSignal) AutoRetry() bool                 { return true }
func (s *RetryWithoutTargetSignal) MaxRetries() int                 { return 3 }
func (s *RetryWithoutTargetSignal) MaxAutoRetries(workflow.Context) int {
	return 0
}
func (s *RetryWithoutTargetSignal) SleepAfter() time.Duration { return 250 * time.Millisecond }
func (s *RetryWithoutTargetSignal) Execute(workflow.Context) error {
	return fmt.Errorf("retry-without-target: failed before creating a target")
}
func (s *RetryWithoutTargetSignal) OnRetry(ctx workflow.Context) error {
	return activities.AwaitPkgWorkflowsFlowUpdateFlowStepTargetStatus(ctx, activities.UpdateFlowStepTargetStatusRequest{
		StepID:            s.TargetStepID,
		Status:            app.Status(app.InstallDeployStatusRetried),
		StatusDescription: "deploy retried",
	})
}

func (s *GroupRetryWithoutTargetSignal) Type() signal.SignalType {
	return GroupRetryWithoutTargetSignalType
}
func (s *GroupRetryWithoutTargetSignal) RetryGroup() bool { return true }

var _ signal.SignalWithAutoRetry = (*RetryWithoutTargetSignal)(nil)
var _ signal.SignalWithMaxRetries = (*RetryWithoutTargetSignal)(nil)
var _ signal.SignalWithMaxAutoRetries = (*RetryWithoutTargetSignal)(nil)
var _ signal.SignalWithOnRetry = (*RetryWithoutTargetSignal)(nil)
var _ signal.SignalWithRetryGroup = (*GroupRetryWithoutTargetSignal)(nil)
var _ signal.SignalWithOnRetry = (*GroupRetryWithoutTargetSignal)(nil)

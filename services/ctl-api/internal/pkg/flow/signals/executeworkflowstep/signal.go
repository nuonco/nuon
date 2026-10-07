package executeworkflowstep

import (
	"time"

	"github.com/go-playground/validator/v10"
	"github.com/pkg/errors"
	"go.temporal.io/sdk/workflow"

	"github.com/nuonco/nuon/pkg/metrics"
	tmetrics "github.com/nuonco/nuon/pkg/temporal/metrics"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/plugins"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/signal"
)

const SignalType signal.SignalType = "execute-workflow-step"

// Policy evaluation metadata keys
const (
	DenyViolationsKey  = "deny_violations"
	WarnViolationsKey  = "warn_violations"
	PassedPolicyIDsKey = "passed_policy_ids"
)

// stepSignal extracts the underlying signal.Signal from a workflow step's QueueSignal,
// returning nil if either is absent. Used for interface type assertions on optional
// signal capabilities (e.g. SignalWithNoOpCheck, SignalWithPolicyEvaluation).
func stepSignal(step *app.WorkflowStep) signal.Signal {
	if step.QueueSignal != nil && step.QueueSignal.Signal != nil {
		return step.QueueSignal.Signal
	}
	return nil
}

// Signal encapsulates the full lifecycle of executing a single workflow step.
// When dispatched to the step queue (e.g. install-workflow-steps), it fetches all
// necessary state from the database and runs the complete step execution flow:
// status updates, inner signal dispatch, approval handling, policy checks, and
// noop plan detection.
type Signal struct {
	StepID        string `json:"step_id"`
	StepName      string `json:"step_name,omitempty"`
	StepIdx       int    `json:"step_idx"`
	StepGroupID   string `json:"step_group_id,omitempty"`
	GroupIdx      int    `json:"group_idx"`
	GroupRetryIdx int    `json:"group_retry_idx"`
	RetryIndex    int    `json:"retry_index"`
	WorkflowID    string `json:"workflow_id"`

	// WorkflowType identifies the kind of workflow that owns this step. Set at
	// dispatch time from the in-scope *app.Workflow so the lifecycle hook can
	// emit workflow_step.lifecycle events without a DB lookup.
	WorkflowType string `json:"workflow_type,omitempty"`

	// OwnerID is the entity that owns the queues (e.g. install ID).
	OwnerID   string `json:"owner_id"`
	OwnerType string `json:"owner_type"`

	// OrgID / OrgName / OwnerName are pass-through fields stamped by the
	// parent execute-workflow signal and forwarded by the step group at
	// dispatch time. Exposed via LifecycleContext so workflow_step lifecycle
	// webhook payloads carry human-readable names without a per-event DB
	// lookup.
	OrgID     string `json:"org_id,omitempty"`
	OrgName   string `json:"org_name,omitempty"`
	OwnerName string `json:"owner_name,omitempty"`

	// TargetQueueName is the queue where the inner signal (the actual step signal)
	// gets enqueued for execution (e.g. "install-signals").
	TargetQueueName string `json:"target_queue_name"`

	// TargetQueueID, when set, is used directly for the inner signal dispatch,
	// bypassing the OwnerID/TargetQueueName lookup.
	TargetQueueID string `json:"target_queue_id,omitempty"`

	// DerivedTimeout is set at dispatch time from the step's TimeoutSeconds.
	// When non-zero, Timeout() returns this instead of the hardcoded fallback.
	DerivedTimeout time.Duration `json:"derived_timeout,omitempty"`

	ResidentFlow        bool `json:"resident_flow,omitempty"`
	DependencyScheduled bool `json:"dependency_scheduled,omitempty"`

	// ResumeApproval marks a dispatch of a step that parked in
	// awaiting-approval and now has a persisted response: Execute skips the
	// inner signal and only applies the response.
	ResumeApproval bool `json:"resume_approval,omitempty"`

	// innerQueueSignalID tracks the currently executing inner signal so that
	// Cancel() can propagate cancellation to it. Set during executeInnerSignal,
	// read during Cancel. Safe because Temporal workflows are single-threaded.
	innerQueueSignalID string

	// finished is set when Execute() completes (success or error). The
	// step-finished update handler blocks until this is true, then returns the
	// step's final status and directive.
	finished bool

	// retried is set by the "was-retried" update handler when the step-group
	// decides to retry this step. It unblocks waitForApprovalResponse so the
	// step can exit cleanly.
	retried bool

	// approved is set by the "approve-plan" update handler to reactively unblock
	// approval waiting instead of polling.
	approved bool

	canceled bool

	// skipped is set by the "skip-step" update handler when the user skips
	// a failed step. It unblocks the await in handleStepError.
	skipped bool

	// approvalResponseID and approvalResponseType are set by the "approve-plan"
	// update handler to pass the response through without re-fetching from DB.
	approvalResponseID   string
	approvalResponseType string

	mw  metrics.Writer
	v   *validator.Validate
	tmw tmetrics.Writer
}

var (
	_ signal.Signal                     = (*Signal)(nil)
	_ signal.SignalWithCancel           = (*Signal)(nil)
	_ signal.SignalWithUpdateHandlers   = (*Signal)(nil)
	_ signal.SignalWithLifecycleContext = (*Signal)(nil)
	_ signal.SignalWithTimeout          = (*Signal)(nil)
	_ signal.SignalWithUnboundedTimeout = (*Signal)(nil)
	_ signal.SignalWithParams           = (*Signal)(nil)
)

func (s *Signal) WithParams(params *signal.Params) {
	s.mw = params.MW
	s.v = params.V
}

func (s *Signal) Timeout() time.Duration {
	if s.DerivedTimeout != 0 {
		return s.DerivedTimeout
	}
	return 30 * 24 * time.Hour
}

func (s *Signal) UnboundedTimeout() bool { return s.DerivedTimeout < 0 }

// LifecycleContext exposes the step + workflow identity to lifecycle hooks so
// they can emit workflow_step.lifecycle.* webhook events without leaking the
// inner signal's operation taxonomy.
func (s *Signal) LifecycleContext() signal.SignalLifecycleContext {
	return signal.SignalLifecycleContext{
		OrgID:        s.OrgID,
		OrgName:      s.OrgName,
		StepID:       s.StepID,
		StepName:     s.StepName,
		WorkflowID:   s.WorkflowID,
		WorkflowType: s.WorkflowType,
		OwnerID:      s.OwnerID,
		OwnerType:    s.OwnerType,
		OwnerName:    s.OwnerName,
		Metadata: map[string]any{
			"step_group_id":   s.StepGroupID,
			"step_idx":        s.StepIdx,
			"group_idx":       s.GroupIdx,
			"group_retry_idx": s.GroupRetryIdx,
			"retry_index":     s.RetryIndex,
		},
	}
}

func (s *Signal) workflowTelemetry() cctx.WorkflowTelemetry {
	telemetry := cctx.WorkflowTelemetry{
		OrgID:        s.OrgID,
		OrgName:      s.OrgName,
		WorkflowID:   s.WorkflowID,
		WorkflowType: s.WorkflowType,
		OwnerID:      s.OwnerID,
		OwnerType:    s.OwnerType,
		OwnerName:    s.OwnerName,
	}
	if s.OwnerType == plugins.TableNameOf[app.Install]() {
		telemetry.InstallID = s.OwnerID
		telemetry.InstallName = s.OwnerName
	}
	return telemetry
}

// RegisterUpdateHandlers registers step-level update handlers on the handler workflow.
// Called by the handler framework after initializeState(), before Execute().
func (s *Signal) RegisterUpdateHandlers(ctx workflow.Context) error {
	if err := workflow.SetUpdateHandlerWithOptions(ctx, "is-retryable",
		s.isRetryableHandler, workflow.UpdateHandlerOptions{}); err != nil {
		return err
	}
	if err := workflow.SetUpdateHandlerWithOptions(ctx, "create-step-retry",
		s.createStepRetryHandler, workflow.UpdateHandlerOptions{}); err != nil {
		return err
	}
	if err := workflow.SetUpdateHandlerWithOptions(ctx, "approve-plan",
		s.approvePlanHandler, workflow.UpdateHandlerOptions{}); err != nil {
		return err
	}
	if err := workflow.SetUpdateHandlerWithOptions(ctx, "cancel-step",
		s.cancelStepHandler, workflow.UpdateHandlerOptions{}); err != nil {
		return err
	}
	if err := workflow.SetUpdateHandlerWithOptions(ctx, "skip-step",
		s.skipStepHandler, workflow.UpdateHandlerOptions{}); err != nil {
		return err
	}
	return nil
}

// CacheWindow holds a finished step handler open so a follow-up signal can
// reuse it via update-with-start. Tests shrink it to shorten drain waits
// (assertTemporalDrained waits for the handler to close).
var CacheWindow = 5 * time.Second

func (s *Signal) SleepAfter() time.Duration { return CacheWindow }

func (s *Signal) Type() signal.SignalType {
	return SignalType
}

func (s *Signal) Validate(ctx workflow.Context) error {
	if s.StepID == "" {
		return errors.New("step_id is required")
	}
	if s.WorkflowID == "" {
		return errors.New("workflow_id is required")
	}
	if s.OwnerID == "" {
		return errors.New("owner_id is required")
	}
	if s.OwnerType == "" {
		return errors.New("owner_type is required")
	}
	// TargetQueueName is optional — when empty, the inner signal is dispatched
	// to the owner's default queue (used with per-step signal queue routing).
	return nil
}

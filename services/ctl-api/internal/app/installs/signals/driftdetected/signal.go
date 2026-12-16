package driftdetected

import (
	"time"

	"github.com/pkg/errors"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"

	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/signal"
)

// SignalType is the queue signal type for a drift-detected notification.
//
// The queue dispatcher emits its lifecycle events (started / succeeded) via the
// shared lifecycle hook machinery, and the interests classifier maps those
// events onto the resource:components / resource:sandboxes axis with
// event:drift.detected slug. Subscribers can opt in via the per-resource
// `drift_detected` flag to be notified ONLY when drift is actually detected
// (not for clean drift scans).
const SignalType signal.SignalType = "drift-detected"

// installWorkflowStepsOwnerType matches the polymorphic type used by
// QueueSignal records that originate from a workflow step.
const installWorkflowStepsOwnerType = "install_workflow_steps"

type Signal struct {
	InstallID         string `json:"install_id"`
	InstallWorkflowID string `json:"install_workflow_id"`
	WorkflowStepID    string `json:"workflow_step_id"`

	// OwnerID / OwnerType reference the entity the drift detection is "for".
	// For component drift it points at the install_deploys row; for sandbox
	// drift it points at the install_sandbox_runs row. The classifier ignores
	// these and resolves the resource from the parent workflow type and the
	// step's own target type — they're carried for downstream payload
	// consumers.
	OwnerID   string `json:"owner_id"`
	OwnerType string `json:"owner_type"`
}

var (
	_ signal.Signal                     = (*Signal)(nil)
	_ signal.SignalWithLifecycleContext = (*Signal)(nil)
	_ signal.SignalWithAutoRetry        = (*Signal)(nil)
	_ signal.SignalWithMaxRetries       = (*Signal)(nil)
)

func (s *Signal) Type() signal.SignalType {
	return SignalType
}

func (s *Signal) AutoRetry() bool { return true }
func (s *Signal) MaxRetries() int { return 5 }

func (s *Signal) LifecycleContext() signal.SignalLifecycleContext {
	installID := &s.InstallID
	if s.InstallID == "" {
		installID = nil
	}
	return signal.SignalLifecycleContext{
		InstallID:  installID,
		Operation:  "drift-detected",
		WorkflowID: s.InstallWorkflowID,
		StepID:     s.WorkflowStepID,
		OwnerID:    s.InstallID,
		OwnerType:  "installs",
	}
}

func (s *Signal) Validate(ctx workflow.Context) error {
	if s.InstallID == "" {
		return errors.New("install_id is required")
	}
	if s.WorkflowStepID == "" {
		return errors.New("workflow_step_id is required")
	}
	return nil
}

func (s *Signal) Execute(ctx workflow.Context) error {
	actCtx := workflow.WithActivityOptions(ctx, workflow.ActivityOptions{
		ScheduleToCloseTimeout: 30 * time.Second,
		StartToCloseTimeout:    15 * time.Second,
		RetryPolicy:            &temporal.RetryPolicy{MaximumAttempts: 2},
	})
	if err := workflow.ExecuteActivity(actCtx, "NotifyReconcileDriftDetected", map[string]string{
		"workflow_step_id": s.WorkflowStepID,
		"install_id":       s.InstallID,
		"owner_id":         s.OwnerID,
		"owner_type":       s.OwnerType,
	}).Get(ctx, nil); err != nil {
		workflow.GetLogger(ctx).Warn("unable to notify reconcile of drift",
			"install_id", s.InstallID, "error", err)
	}
	return nil
}

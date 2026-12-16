package reconcileinstall

import (
	"errors"
	"time"

	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"

	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/callback"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/catalog"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/signal"
)

const SignalType signal.SignalType = "reconcile-install"

func init() {
	catalog.Register(SignalType, func() signal.Signal { return &Signal{} })
}

type Signal struct {
	InstallID   string   `json:"install_id"`
	WorkflowIDs []string `json:"workflow_ids"`
	Draining    bool     `json:"draining,omitempty"`
}

type WatchRequest struct {
	InstallID  string
	WorkflowID string
	Callback   callback.Ref
}

func (*Signal) Type() signal.SignalType   { return SignalType }
func (*Signal) SleepAfter() time.Duration { return 0 }

func (s *Signal) Validate(workflow.Context) error {
	if s.InstallID == "" || len(s.WorkflowIDs) == 0 || (!s.Draining && len(s.WorkflowIDs) != 1) {
		return errors.New("expected an install and its reconcile workflow or draining deployments")
	}
	return nil
}

func (s *Signal) Execute(ctx workflow.Context) error {
	ctx = workflow.WithActivityOptions(ctx, workflow.ActivityOptions{
		StartToCloseTimeout: time.Minute,
		RetryPolicy:         &temporal.RetryPolicy{MaximumAttempts: 3},
	})
	err := s.followUp(ctx)
	if err != nil && !s.Draining && ctx.Err() == nil {
		return errors.Join(err, workflow.ExecuteActivity(ctx, "MarkReconcileHandoffFailed", s.WorkflowIDs[0]).Get(ctx, nil))
	}
	return err
}

func (s *Signal) followUp(ctx workflow.Context) error {
	for _, id := range s.WorkflowIDs {
		ref := callback.New(ctx, id)
		req := WatchRequest{InstallID: s.InstallID, WorkflowID: id, Callback: ref}
		var done bool
		if err := workflow.ExecuteActivity(ctx, "WatchReconcileWorkflow", req).Get(ctx, &done); err != nil {
			return err
		}
		if !done {
			_, err := callback.AwaitWithTimeout(ctx, ref, callback.HumanGatedTimeout)
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if errors.Is(err, callback.ErrAwaitTimeout) {
				break
			}
		}
	}
	return workflow.ExecuteActivity(ctx, "FinishReconcileHandoff", *s).Get(ctx, nil)
}

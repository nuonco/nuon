package awaitrunnerhealthy

import (
	"time"

	"github.com/pkg/errors"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"
	"go.uber.org/zap"

	"github.com/go-playground/validator/v10"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/installs/worker/activities"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/log"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/signal"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/workflows/poll"
	statusactivities "github.com/nuonco/nuon/services/ctl-api/internal/pkg/workflows/status/activities"
)

const SignalType signal.SignalType = "await-runner-healthy"

type Mode string

const (
	ModeStartup       Mode = "startup"
	ModeRequireActive Mode = "require-active"
)

type Signal struct {
	InstallID      string `json:"install_id"`
	WorkflowStepID string `json:"workflow_step_id"`
	Mode           Mode   `json:"mode"`

	v *validator.Validate
}

var (
	_ signal.Signal                   = (*Signal)(nil)
	_ signal.SignalWithParams         = (*Signal)(nil)
	_ signal.SignalWithStepContext    = (*Signal)(nil)
	_ signal.SignalWithAutoRetry      = (*Signal)(nil)
	_ signal.SignalWithMaxAutoRetries = (*Signal)(nil)
	_ signal.SignalWithSkippable      = (*Signal)(nil)
)

func (s *Signal) AutoRetry() bool { return true }
func (s *Signal) Skippable() bool { return false }

// Manual retry remains available if the runner is repaired, but another
// automatic one-hour poll cannot repair it.
func (s *Signal) MaxAutoRetries(ctx workflow.Context) int { return 0 }

func (s *Signal) WithParams(params *signal.Params) {
	s.v = params.V
}

func (s *Signal) Type() signal.SignalType {
	return SignalType
}

func (s *Signal) SetStepContext(stepID, flowID string) {
	s.WorkflowStepID = stepID
}

func (s *Signal) Validate(ctx workflow.Context) error {
	if s.InstallID == "" {
		return errors.New("install_id is required")
	}
	if s.Mode != "" && s.Mode != ModeStartup && s.Mode != ModeRequireActive {
		return errors.Errorf("unsupported runner readiness mode %q", s.Mode)
	}

	// Validate that the install exists
	_, err := activities.AwaitGetByInstallID(ctx, s.InstallID)
	if err != nil {
		return errors.Wrap(err, "install not found")
	}

	return nil
}

func (s *Signal) Execute(ctx workflow.Context) error {
	// Get the install
	install, err := activities.AwaitGetByInstallID(ctx, s.InstallID)
	if err != nil {
		return errors.Wrap(err, "unable to get install")
	}

	// Get the runner
	runner, err := activities.AwaitGetRunnerByID(ctx, install.RunnerID)
	if err != nil {
		return errors.Wrap(err, "unable to get runner")
	}

	// A runner disabled by the install stack will never report a healthy
	// process, so waiting out the poll window would stall the workflow for an
	// hour and then fail it. Nothing downstream can run without a runner
	// either, but that is the deploy steps' problem to report, not this
	// step's.
	if runnerDisabled(runner) {
		if s.WorkflowStepID != "" {
			// The step executor only preserves a status it recognises as a skip,
			// so write auto-skipped here rather than letting it default to
			// success for a wait that never happened.
			if err := statusactivities.AwaitPkgStatusUpdateFlowStepStatus(ctx, statusactivities.UpdateStatusRequest{
				ID: s.WorkflowStepID,
				Status: app.CompositeStatus{
					Status:                 app.StatusAutoSkipped,
					StatusHumanDescription: "runner is disabled by the install stack",
				},
			}); err != nil {
				return errors.Wrap(err, "unable to mark step auto-skipped for disabled runner")
			}
		}
		return nil
	}

	// Determine the process type to poll based on runner group type
	processType := app.InstallProcessForRunnerGroupType(runner.RunnerGroup.Type)
	if processType == app.RunnerProcessTypeUnknown {
		return errors.Errorf("unsupported runner group type %s for health checking", runner.RunnerGroup.Type)
	}

	// Update the workflow step target if step ID is available
	if s.WorkflowStepID != "" {
		if err := activities.AwaitUpdateInstallWorkflowStepTarget(ctx, activities.UpdateInstallWorkflowStepTargetRequest{
			StepID:         s.WorkflowStepID,
			StepTargetID:   runner.ID,
			StepTargetType: "runners",
		}); err != nil {
			return errors.Wrap(err, "unable to update workflow step target")
		}
	}

	// Poll for runner process health
	processReq := activities.GetCurrentRunnerProcessRequest{
		RunnerID:    runner.ID,
		ProcessType: processType,
	}

	if s.Mode == "" {
		if runnerCannotBecomeHealthy(runner.Status) {
			return errors.Errorf("runner is %s and cannot process jobs; check the runner status and try again", runner.Status)
		}
		return s.awaitActiveProcess(ctx, processReq)
	}
	if s.Mode == ModeRequireActive {
		if runnerStarting(runner.Status) {
			return s.awaitActiveProcess(ctx, processReq)
		}
		err := requireActiveProcess(ctx, processReq)
		if err == nil || runner.Status != app.RunnerStatusActive {
			return err
		}
		if workflow.GetVersion(ctx, "await-first-install-process-v1", workflow.DefaultVersion, 1) == workflow.DefaultVersion {
			return err
		}
		if !installProcessStarting(ctx, processReq) {
			return err
		}
		return s.awaitActiveProcessFor(ctx, processReq, firstProcessTimeout)
	}
	return s.awaitActiveProcess(ctx, processReq)
}

// firstProcessTimeout bounds the wait for a process that usually takes about a minute.
const firstProcessTimeout = 5 * time.Minute

// installProcessStarting reports a first boot: the management process marks the
// runner active about a minute before its install process registers. A process
// that turned active since the first read counts too.
func installProcessStarting(ctx workflow.Context, processReq activities.GetCurrentRunnerProcessRequest) bool {
	if processReq.ProcessType != app.RunnerProcessTypeInstall {
		return false
	}
	process, err := activities.AwaitGetCurrentRunnerProcess(ctx, processReq)
	if err != nil {
		var appErr *temporal.ApplicationError
		if !errors.As(err, &appErr) || appErr.Type() != "not found" {
			return false
		}
		mng, err := activities.AwaitGetCurrentRunnerProcess(ctx, activities.GetCurrentRunnerProcessRequest{
			RunnerID: processReq.RunnerID, ProcessType: app.RunnerProcessTypeMng,
		})
		return err == nil && mng.ProcessStatus() == app.RunnerProcessStatusActive
	}
	status := process.ProcessStatus()
	return status == app.RunnerProcessStatusActive || status == app.RunnerProcessStatus(app.StatusPending)
}

func requireActiveProcess(ctx workflow.Context, processReq activities.GetCurrentRunnerProcessRequest) error {
	process, err := activities.AwaitGetCurrentRunnerProcess(ctx, processReq)
	if err != nil {
		var appErr *temporal.ApplicationError
		if errors.As(err, &appErr) && appErr.Type() == "not found" {
			return errors.Wrap(poll.NonRetryableError, "runner has no active process; check the runner status and try again")
		}
		return errors.Wrap(err, "unable to get current runner process")
	}
	if process.ProcessStatus() != app.RunnerProcessStatusActive {
		return errors.Wrapf(poll.NonRetryableError, "runner process is %s; check the runner status and try again", process.ProcessStatus())
	}
	return nil
}

func (s *Signal) awaitActiveProcess(ctx workflow.Context, processReq activities.GetCurrentRunnerProcessRequest) error {
	return s.awaitActiveProcessFor(ctx, processReq, time.Hour)
}

func (s *Signal) awaitActiveProcessFor(ctx workflow.Context, processReq activities.GetCurrentRunnerProcessRequest, timeout time.Duration) error {
	if err := poll.Poll(ctx, s.v, poll.PollOpts{
		MaxTS:           workflow.Now(ctx).Add(timeout),
		InitialInterval: time.Second * 15,
		MaxInterval:     time.Minute * 1,
		BackoffFactor:   1.1,
		Fn: func(ctx workflow.Context) error {
			process, err := activities.AwaitGetCurrentRunnerProcess(ctx, processReq)
			if err != nil {
				return err
			}

			if process.ProcessStatus() != app.RunnerProcessStatusActive {
				return errors.Errorf("runner process is not healthy (status: %s)", process.ProcessStatus())
			}
			return nil
		},
		PostAttemptHook: func(ctx workflow.Context, dur time.Duration) error {
			l, err := log.WorkflowLogger(ctx)
			if err != nil {
				return errors.Wrap(err, "unable to get workflow logger")
			}

			l.Debug("checking runner process status again", zap.Duration("next_check_in", dur))
			return nil
		},
	}); err != nil {
		return errors.Wrap(err, "runner process did not become healthy")
	}

	return nil
}

func runnerDisabled(runner *app.Runner) bool {
	return runner.Status == app.RunnerStatusDisabled || runner.StatusV2.Status == app.Status(app.RunnerStatusDisabled)
}

func runnerStarting(status app.RunnerStatus) bool {
	switch status {
	case app.RunnerStatusAwaitingHeartbeat, app.RunnerStatusProvisioning, app.RunnerStatusReprovisioning:
		return true
	}
	return false
}

func runnerCannotBecomeHealthy(status app.RunnerStatus) bool {
	return status == app.RunnerStatusOffline || status == app.RunnerStatusError
}

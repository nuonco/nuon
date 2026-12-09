package registryprune

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/pkg/errors"
	"go.temporal.io/sdk/workflow"
	"go.uber.org/zap"

	"github.com/nuonco/nuon/pkg/config"
	plantypes "github.com/nuonco/nuon/pkg/plans/types"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/installs/worker/activities"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/installs/worker/plan"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
	dbgenerics "github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/generics"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/log"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/signal"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/workflows/job"
	jobactivities "github.com/nuonco/nuon/services/ctl-api/internal/pkg/workflows/job/activities"
)

const SignalType signal.SignalType = "registry-prune"

const MaxDeletes = 200

type Signal struct {
	InstallID       string `json:"install_id"`
	DryRun          bool   `json:"dry_run,omitempty"`
	GracePeriodDays *int   `json:"grace_period_days,omitempty"`

	runnerJobID string
}

var (
	_ signal.Signal                     = (*Signal)(nil)
	_ signal.SignalWithLifecycleContext = (*Signal)(nil)
	_ signal.SignalWithCancel           = (*Signal)(nil)
)

func (s *Signal) Type() signal.SignalType {
	return SignalType
}

func (s *Signal) LifecycleContext() signal.SignalLifecycleContext {
	return signal.SignalLifecycleContext{
		InstallID: &s.InstallID,
		Operation: string(SignalType),
	}
}

func (s *Signal) Validate(ctx workflow.Context) error {
	if s.InstallID == "" {
		return fmt.Errorf("install_id is required")
	}
	if _, err := activities.AwaitGetByInstallID(ctx, s.InstallID); err != nil {
		return fmt.Errorf("install not found: %w", err)
	}
	return nil
}

func (s *Signal) Cancel(ctx workflow.Context) error {
	cancelCtx, cancel := workflow.NewDisconnectedContext(ctx)
	defer cancel()
	if s.runnerJobID != "" {
		jobactivities.AwaitPkgWorkflowsJobCancelJobByID(cancelCtx, s.runnerJobID)
	}
	return nil
}

func (s *Signal) Execute(ctx workflow.Context) error {
	l, err := log.WorkflowLogger(ctx)
	if err != nil {
		return errors.Wrap(err, "unable to create logger")
	}
	l = l.With(zap.String("install_id", s.InstallID))

	disabled, err := activities.AwaitIsRunnerDisabled(ctx, activities.IsRunnerDisabledRequest{InstallID: s.InstallID})
	if err != nil {
		return fmt.Errorf("unable to check whether the install runner is disabled: %w", err)
	}
	if disabled.Disabled {
		l.Info("install runner is disabled, skipping registry prune")
		return nil
	}

	install, err := activities.AwaitGetByInstallID(ctx, s.InstallID)
	if err != nil {
		return errors.Wrap(err, "unable to get install")
	}
	if install.SandboxMode.Bool {
		l.Info("install is in sandbox mode, skipping registry prune")
		return nil
	}

	stack, err := activities.AwaitGetInstallStackByInstallID(ctx, s.InstallID)
	if err != nil {
		if dbgenerics.IsGormErrRecordNotFound(err) {
			l.Info("install has no stack yet, skipping registry prune")
			return nil
		}
		return errors.Wrap(err, "unable to get install stack")
	}
	// TODO: allow GCP and Azure installs once the runner has Artifact Registry and ACR registry implementations.
	if stack.InstallStackOutputs.AWSStackOutputs == nil {
		l.Info("registry pruning only supports aws installs, skipping registry prune")
		return nil
	}

	var graceOverride *time.Duration
	if s.GracePeriodDays != nil {
		d := time.Duration(*s.GracePeriodDays) * 24 * time.Hour
		graceOverride = &d
	}

	keepSetAt := workflow.Now(ctx)
	tags, err := activities.AwaitGetRegistryPruneTags(ctx, &activities.GetRegistryPruneTagsRequest{
		InstallID:           s.InstallID,
		SharedRepo:          stack.InstallStackOutputs.AWSStackOutputs != nil,
		GracePeriodOverride: graceOverride,
		IncludeWhenOff:      s.DryRun,
	})
	if err != nil {
		return fmt.Errorf("unable to compute registry prune tags: %w", err)
	}
	if tags.SkipReason != "" {
		if tags.SkipWarning {
			l.Warn("skipping registry prune", zap.String("reason", tags.SkipReason))
		} else {
			l.Info("skipping registry prune", zap.String("reason", tags.SkipReason))
		}
		return nil
	}

	run, dryRun := runMode(tags.Mode, s.DryRun)
	if !run {
		l.Info("registry retention is off, skipping registry prune")
		return nil
	}
	if len(tags.OwnedTags) == 0 {
		l.Info("install has no synced tags, skipping registry prune")
		return nil
	}

	wfID := workflow.GetInfo(ctx).WorkflowExecution.ID
	planResp, err := plan.AwaitCreatePruneOCIPlan(ctx, &plan.CreatePruneOCIPlanRequest{
		InstallID:   s.InstallID,
		DryRun:      dryRun,
		OwnedTags:   tags.OwnedTags,
		KeepTags:    tags.KeepTags,
		GracePeriod: tags.GracePeriod,
		MaxDeletes:  MaxDeletes,
		WorkflowID:  fmt.Sprintf("%s-create-oci-prune-plan", wfID),
	})
	if err != nil {
		return errors.Wrap(err, "unable to create prune plan")
	}
	if planResp.Plan == nil {
		l.Info("skipping registry prune", zap.String("reason", planResp.SkipReason))
		return nil
	}

	newDeploys, err := activities.AwaitCountInstallDeploysSince(ctx, &activities.CountInstallDeploysSinceRequest{
		InstallID: s.InstallID,
		Since:     keepSetAt.Add(-time.Minute),
	})
	if err != nil {
		return errors.Wrap(err, "unable to check for new deploys")
	}
	if newDeploys.Count > 0 {
		l.Info("install deployed while the keep set was computed, skipping registry prune until the next run")
		return nil
	}

	logStream, err := activities.AwaitCreateLogStream(ctx, activities.CreateLogStreamRequest{
		InstallID: s.InstallID,
	})
	if err != nil {
		return errors.Wrap(err, "unable to create log stream")
	}
	defer func() {
		closeCtx, cancel := workflow.NewDisconnectedContext(ctx)
		defer cancel()
		activities.AwaitCloseLogStreamByLogStreamID(closeCtx, logStream.ID)
	}()
	ctx = cctx.SetLogStreamWorkflowContext(ctx, logStream)

	runnerJob, err := activities.AwaitCreateOCIPruneJob(ctx, &activities.CreateOCIPruneJobRequest{
		RunnerID:    install.RunnerID,
		InstallID:   s.InstallID,
		LogStreamID: logStream.ID,
		Metadata: map[string]string{
			"install_id": s.InstallID,
			"dry_run":    fmt.Sprintf("%t", dryRun),
		},
	})
	if err != nil {
		return errors.Wrap(err, "unable to create runner job")
	}
	s.runnerJobID = runnerJob.ID

	planJSON, err := json.Marshal(planResp.Plan)
	if err != nil {
		return errors.Wrap(err, "unable to marshal prune plan")
	}
	if err := activities.AwaitSaveRunnerJobPlan(ctx, &activities.SaveRunnerJobPlanRequest{
		JobID:    runnerJob.ID,
		PlanJSON: string(planJSON),
		CompositePlan: plantypes.CompositePlan{
			PruneOCIPlan: planResp.Plan,
		},
	}); err != nil {
		return errors.Wrap(err, "unable to save runner job plan")
	}

	if _, err := job.AwaitExecuteJob(ctx, &job.ExecuteJobRequest{
		RunnerID:   install.RunnerID,
		JobID:      runnerJob.ID,
		WorkflowID: fmt.Sprintf("%s-execute-job", wfID),
	}); err != nil {
		return fmt.Errorf("registry prune job failed: %w", err)
	}

	finished, err := activities.AwaitGetJobByID(ctx, runnerJob.ID)
	if err != nil {
		return errors.Wrap(err, "unable to get runner job")
	}
	result := finished.ParsedOutputs["prune"]
	var outcome string
	if m, ok := result.(map[string]any); ok {
		outcome, _ = m["outcome"].(string)
	}
	fields := []zap.Field{
		zap.String("runner_job_id", runnerJob.ID),
		zap.Bool("dry_run", dryRun),
		zap.String("outcome", outcome),
		zap.Any("result", result),
	}
	if outcome == "permission_denied" || outcome == "partial" {
		l.Warn("registry prune finished without deleting everything planned", fields...)
		return fmt.Errorf("registry prune finished with outcome %s", outcome)
	}
	l.Info("registry prune finished", fields...)
	return nil
}

func runMode(mode string, forceDryRun bool) (bool, bool) {
	if mode == config.RegistryRetentionModeOff && !forceDryRun {
		return false, false
	}
	return true, forceDryRun || mode != config.RegistryRetentionModeEnforce
}

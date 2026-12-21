package controlplanejob

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/go-playground/validator/v10"
	"github.com/jackc/pgx/v5/pgtype"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/temporal"
	"go.uber.org/fx"
	"go.uber.org/zap"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/nuonco/nuon/pkg/metrics"
	plantypes "github.com/nuonco/nuon/pkg/plans/types"
	"github.com/nuonco/nuon/pkg/redact"
	runnercontrolplane "github.com/nuonco/nuon/pkg/runner/controlplane"
	"github.com/nuonco/nuon/pkg/runner/errcapture"
	"github.com/nuonco/nuon/pkg/sourceidentity"
	"github.com/nuonco/nuon/sdks/nuon-runner-go/models"

	"github.com/nuonco/nuon/services/ctl-api/internal"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	cloudconnections "github.com/nuonco/nuon/services/ctl-api/internal/app/cloud-connections"
	cloudconnectionshelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/cloud-connections/helpers"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/runners/errparse"
	_ "github.com/nuonco/nuon/services/ctl-api/internal/app/runners/errparse/all"
	runnerhelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/runners/helpers"
	vcshelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/vcs/helpers"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/account"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/blobstore"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/buildisolation"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/buildsource"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/compositeerrors"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/scopes"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/kafka"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/ociregistrytoken"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/orgregistry"
	statusactivities "github.com/nuonco/nuon/services/ctl-api/internal/pkg/workflows/status/activities"
)

type Activities struct {
	db                      *gorm.DB
	chDB                    *gorm.DB
	cfg                     *internal.Config
	l                       *zap.Logger
	mw                      metrics.Writer
	blobSvc                 blobstore.Service
	statusActivities        *statusactivities.Activities
	kafka                   *kafka.Producer
	cloudConnectionsHelpers cloudconnections.ImageAuthorizer
	vcsHelpers              *vcshelpers.Helpers
	orgRegistry             *orgregistry.Client
	acctClient              *account.Client

	dispatcherOnce sync.Once
	dispatcher     *buildisolation.Dispatcher
	dispatcherErr  error
}

type ActivityParams struct {
	fx.In

	V    *validator.Validate
	DB   *gorm.DB `name:"psql"`
	CHDB *gorm.DB `name:"ch"`
	Cfg  *internal.Config
	L    *zap.Logger
	MW   metrics.Writer

	BlobSvc                 blobstore.Service
	StatusActivities        *statusactivities.Activities `optional:"true"`
	Kafka                   *kafka.Producer
	CloudConnectionsHelpers *cloudconnectionshelpers.Helpers
	VcsHelpers              *vcshelpers.Helpers
	AcctClient              *account.Client
}

func NewActivities(params ActivityParams) *Activities {
	statusActs := params.StatusActivities
	if statusActs == nil {
		statusActs = statusactivities.New(statusactivities.Params{DB: params.DB, MW: params.MW, L: params.L})
	}
	return &Activities{
		db:                      params.DB,
		chDB:                    params.CHDB,
		cfg:                     params.Cfg,
		l:                       params.L,
		mw:                      params.MW,
		blobSvc:                 params.BlobSvc,
		statusActivities:        statusActs,
		kafka:                   params.Kafka,
		cloudConnectionsHelpers: params.CloudConnectionsHelpers,
		vcsHelpers:              params.VcsHelpers,
		orgRegistry:             orgregistry.New(params.V, params.DB, params.Cfg),
		acctClient:              params.AcctClient,
	}
}

func (a *Activities) AllActivities() []any {
	return []any{
		a.ControlPlaneJobEnsureExecution,
		a.ControlPlaneJobRunJob,
		a.ControlPlaneJobFinalize,
	}
}

var ErrJobNotInProgress = errors.New("runner job is not in progress")

const isolatedTokenGrace = 10 * time.Minute

type EnsureExecutionResponse struct {
	ExecutionID         string        `json:"execution_id"`
	JobExecutionTimeout time.Duration `json:"job_execution_timeout"`
}

// @temporal-gen-v2 activity
// @as-wrapper
// @wrapper-prefix ControlPlaneJob
func (a *Activities) ensureExecution(ctx context.Context, jobID string) (*EnsureExecutionResponse, error) {
	var job app.RunnerJob
	var execution app.RunnerJobExecution
	if err := a.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.
			Scopes(scopes.WithDisableViews).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Where(&app.RunnerJob{ID: jobID}).
			First(&job).Error; err != nil {
			return fmt.Errorf("unable to get runner job: %w", err)
		}
		if job.Executor != app.RunnerJobExecutorControlPlane {
			return fmt.Errorf("runner job %s has executor %q, not %q", job.ID, job.Executor, app.RunnerJobExecutorControlPlane)
		}
		if job.Status.IsTerminal() {
			return fmt.Errorf("runner job %s is already %s", job.ID, job.Status)
		}

		res := tx.
			Where(&app.RunnerJobExecution{RunnerJobID: job.ID}).
			Order("created_at desc").
			First(&execution)
		if res.Error != nil && res.Error != gorm.ErrRecordNotFound {
			return fmt.Errorf("unable to get existing job execution: %w", res.Error)
		}
		if res.Error == gorm.ErrRecordNotFound || !execution.Status.IsRunning() {
			execution = app.RunnerJobExecution{RunnerJobID: job.ID, Status: app.RunnerJobExecutionStatusPending}
			if err := tx.Create(&execution).Error; err != nil {
				return fmt.Errorf("unable to create runner job execution: %w", err)
			}
		}
		return nil
	}); err != nil {
		return nil, err
	}

	ctx = cctx.SetOrgIDContext(ctx, job.OrgID)
	ctx = cctx.SetAccountIDContext(ctx, job.CreatedByID)
	if job.StartedAt.IsZero() {
		if err := a.db.WithContext(ctx).
			Model(&app.RunnerJob{ID: job.ID}).
			Update("started_at", time.Now().UTC()).Error; err != nil {
			return nil, fmt.Errorf("unable to update runner job started_at: %w", err)
		}
	}
	if err := a.updateJob(ctx, job.ID, app.RunnerJobStatusInProgress, "in-progress"); err != nil {
		return nil, err
	}
	timeout := job.ExecutionTimeout
	if timeout > 0 && buildisolation.MayApply(a.cfg, job.Type) {
		timeout += buildisolation.StartupGrace
	}
	return &EnsureExecutionResponse{ExecutionID: execution.ID, JobExecutionTimeout: timeout}, nil
}

// @temporal-gen-v2 activity
// @as-wrapper
// @wrapper-prefix ControlPlaneJob
func (a *Activities) runJob(ctx context.Context, jobID, executionID string) error {
	activity.RecordHeartbeat(ctx, "starting")
	stopHeartbeat := runnercontrolplane.HeartbeatUntilDone(ctx, func() { activity.RecordHeartbeat(ctx, "running") })
	defer stopHeartbeat()

	job, err := a.getJob(ctx, jobID)
	if err != nil {
		return err
	}
	var execution app.RunnerJobExecution
	if err := a.db.WithContext(ctx).Where(&app.RunnerJobExecution{ID: executionID, RunnerJobID: jobID}).First(&execution).Error; err != nil {
		return fmt.Errorf("unable to get runner job execution: %w", err)
	}
	ctx = cctx.SetOrgIDContext(ctx, job.OrgID)
	ctx = cctx.SetAccountIDContext(ctx, job.CreatedByID)
	capture := errcapture.New()
	ctx = errcapture.NewContext(ctx, capture)

	isolated := false
	if buildisolation.MayApply(a.cfg, job.Type) {
		var org app.Org
		if err := a.db.WithContext(ctx).Select("id", "sandbox_mode").Where(&app.Org{ID: job.OrgID}).First(&org).Error; err != nil {
			return fmt.Errorf("unable to get org: %w", err)
		}
		isolated = buildisolation.Applies(a.cfg, &org, job.Type)
	}

	if isolated {
		err = a.runIsolated(ctx, job, &execution)
	} else {
		err = a.runInProcess(ctx, job, &execution)
	}
	if err != nil {
		if failureErr := a.ensureFailureResult(ctx, jobID, executionID, err.Error()); failureErr != nil {
			a.l.Warn("unable to persist control-plane failure result", zap.Error(failureErr))
		}
		if errors.Is(err, context.Canceled) {
			return temporal.NewCanceledError()
		}
		return err
	}
	return nil
}

func (a *Activities) runInProcess(ctx context.Context, job *app.RunnerJob, execution *app.RunnerJobExecution) error {
	executor, err := runnercontrolplane.NewExecutor(a, a.l, runnercontrolplane.Config{GitRef: a.cfg.GitRef, ManagedRegistryHost: a.cfg.ManagedRegistryDialHost()})
	if err != nil {
		return fmt.Errorf("unable to create control-plane executor: %w", err)
	}
	return executor.Execute(ctx, toRunnerJobModel(job), toRunnerExecutionModel(execution))
}

func (a *Activities) getDispatcher() (*buildisolation.Dispatcher, error) {
	a.dispatcherOnce.Do(func() {
		a.dispatcher, a.dispatcherErr = buildisolation.New(a.cfg)
	})
	if a.dispatcherErr != nil {
		return nil, fmt.Errorf("unable to create build dispatcher: %w", a.dispatcherErr)
	}
	return a.dispatcher, nil
}

func (a *Activities) runIsolated(ctx context.Context, job *app.RunnerJob, execution *app.RunnerJobExecution) error {
	dispatcher, err := a.getDispatcher()
	if err != nil {
		return err
	}

	timeout := job.ExecutionTimeout
	if timeout <= 0 {
		timeout = time.Hour
	}
	token, err := a.acctClient.IssueControlPlaneJobToken(ctx, job.OrgID, job.ID, timeout+isolatedTokenGrace)
	if err != nil {
		return fmt.Errorf("unable to issue build executor token: %w", err)
	}
	var revoked atomic.Bool
	revoke := func() {
		if revoked.Load() {
			return
		}
		if a.revokeJobTokens(job.ID) {
			revoked.Store(true)
		}
	}
	defer revoke()

	a.l.Info("dispatching isolated control-plane build",
		zap.String("runner_job.id", job.ID),
		zap.String("runner_job.type", string(job.Type)),
		zap.String("isolation", a.cfg.ControlPlaneBuildIsolation),
	)
	return dispatcher.Run(ctx, buildisolation.Request{
		OrgID:       job.OrgID,
		JobID:       job.ID,
		ExecutionID: execution.ID,
		Token:       token.Token,
		Timeout:     timeout,
		Revoke:      revoke,
	})
}

func (a *Activities) revokeJobTokens(jobID string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := a.acctClient.RevokeControlPlaneJobTokens(ctx, jobID); err != nil {
		a.l.Warn("unable to revoke build executor token", zap.String("runner_job.id", jobID), zap.Error(err))
		return false
	}
	return true
}

type FinalizeOutcome struct {
	Status app.RunnerJobExecutionStatus `json:"status"`
	Error  string                       `json:"error,omitempty"`
}

type FinalizeResponse struct {
	Status  app.RunnerJobExecutionStatus `json:"status"`
	Message string                       `json:"message,omitempty"`
}

// @temporal-gen-v2 activity
// @as-wrapper
// @wrapper-prefix ControlPlaneJob
func (a *Activities) finalize(ctx context.Context, jobID, executionID string, outcome FinalizeOutcome) (*FinalizeResponse, error) {
	job, err := a.getJob(ctx, jobID)
	if err != nil {
		return nil, err
	}
	if buildisolation.MayApply(a.cfg, job.Type) {
		a.revokeJobTokens(jobID)
		if outcome.Status != app.RunnerJobExecutionStatusFinished {
			dispatcher, err := a.getDispatcher()
			if err == nil {
				err = dispatcher.Delete(ctx, executionID)
			}
			if err != nil {
				a.l.Warn("unable to delete build executor job", zap.String("runner_job.id", jobID), zap.Error(err))
			}
		}
	}
	ctx = cctx.SetOrgIDContext(ctx, job.OrgID)
	ctx = cctx.SetAccountIDContext(ctx, job.CreatedByID)

	var execution app.RunnerJobExecution
	if err := a.db.WithContext(ctx).
		Where(&app.RunnerJobExecution{ID: executionID, RunnerJobID: jobID}).
		First(&execution).Error; err != nil {
		return nil, fmt.Errorf("unable to get runner job execution: %w", err)
	}

	execStatus := outcome.Status
	if execStatus == "" {
		execStatus = app.RunnerJobExecutionStatusFinished
	}
	if !execution.Status.IsRunning() {
		execStatus = execution.Status
	}

	description := "finished"
	failureMessage := ""
	if execStatus != app.RunnerJobExecutionStatusFinished {
		if err := a.ensureFailureResult(ctx, jobID, executionID, outcome.Error); err != nil {
			return nil, err
		}
		failureMessage = a.failureMessage(ctx, executionID, outcome.Error, execStatus)
		description = failureMessage
	}
	if _, err := a.UpdateJobExecution(ctx, jobID, executionID, &models.ServiceUpdateRunnerJobExecutionRequest{Status: models.AppRunnerJobExecutionStatus(execStatus), StatusDescription: description}); err != nil {
		return nil, err
	}
	if err := a.db.WithContext(ctx).Where(&app.RunnerJobExecution{ID: executionID, RunnerJobID: jobID}).First(&execution).Error; err != nil {
		return nil, fmt.Errorf("unable to refresh runner job execution: %w", err)
	}
	jobStatus := jobStatusForExecution(execution.Status)
	if err := a.updateJob(ctx, jobID, jobStatus, description); err != nil {
		return nil, err
	}
	job, err = a.getJob(ctx, jobID)
	if err != nil {
		return nil, err
	}
	effectiveStatus := execution.Status
	if job.Status.IsTerminal() && job.Status != app.RunnerJobStatusFinished {
		effectiveStatus = executionStatusForJob(job.Status)
	}
	if err := a.db.WithContext(ctx).
		Model(&app.RunnerJob{ID: jobID}).
		Update("finished_at", time.Now().UTC()).Error; err != nil {
		return nil, fmt.Errorf("unable to update runner job finished_at: %w", err)
	}
	if effectiveStatus != app.RunnerJobExecutionStatusFinished && failureMessage == "" {
		failureMessage = string(effectiveStatus)
	}
	return &FinalizeResponse{Status: effectiveStatus, Message: failureMessage}, nil
}

func (a *Activities) failureMessage(ctx context.Context, executionID, rawError string, status app.RunnerJobExecutionStatus) string {
	var result app.RunnerJobExecutionResult
	err := a.db.WithContext(ctx).
		Select("id", "runner_job_execution_id", "composite_error").
		Where(&app.RunnerJobExecutionResult{RunnerJobExecutionID: executionID}).
		Order("created_at desc").
		First(&result).Error
	switch {
	case err == nil:
		if result.CompositeError != nil && result.CompositeError.Message != "" {
			return truncateStatusDescription(result.CompositeError.Message)
		}
	case !errors.Is(err, gorm.ErrRecordNotFound):
		a.l.Warn("unable to read control-plane failure result",
			zap.String("runner_job_execution_id", executionID),
			zap.Error(err))
	}

	if message := compositeerrors.ConciseMessage(rawError); message != "" {
		return message
	}
	return string(status)
}

func jobStatusForExecution(status app.RunnerJobExecutionStatus) app.RunnerJobStatus {
	switch status {
	case app.RunnerJobExecutionStatusFinished:
		return app.RunnerJobStatusFinished
	case app.RunnerJobExecutionStatusTimedOut:
		return app.RunnerJobStatusTimedOut
	case app.RunnerJobExecutionStatusCancelled:
		return app.RunnerJobStatusCancelled
	case app.RunnerJobExecutionStatusNotAttempted:
		return app.RunnerJobStatusNotAttempted
	default:
		return app.RunnerJobStatusFailed
	}
}

func (a *Activities) GetJobPlanJSON(ctx context.Context, jobID string) (string, error) {
	var plan app.RunnerJobPlan
	if err := a.db.WithContext(ctx).Where(&app.RunnerJobPlan{RunnerJobID: jobID}).First(&plan).Error; err != nil {
		return "", fmt.Errorf("unable to get runner job plan: %w", err)
	}
	return plan.PlanJSON, nil
}

func (a *Activities) GetJobCompositePlan(ctx context.Context, jobID string) (*models.PlantypesCompositePlan, error) {
	compositePlan, err := a.storedCompositePlan(ctx, jobID)
	if err != nil {
		return nil, err
	}

	compositePlan, err = runnerhelpers.ResumeBuildSource(ctx, a.db, jobID, compositePlan)
	if err != nil {
		return nil, err
	}
	if err := a.authorizeImageSource(ctx, jobID, compositePlan); err != nil {
		return nil, err
	}

	contents, err := json.Marshal(compositePlan)
	if err != nil {
		return nil, fmt.Errorf("unable to marshal composite plan: %w", err)
	}
	var result models.PlantypesCompositePlan
	if err := json.Unmarshal(contents, &result); err != nil {
		return nil, fmt.Errorf("unable to convert composite plan: %w", err)
	}
	return &result, nil
}

func (a *Activities) storedCompositePlan(ctx context.Context, jobID string) (*plantypes.CompositePlan, error) {
	var plan app.RunnerJobPlan
	if err := a.db.WithContext(ctx).Where(&app.RunnerJobPlan{RunnerJobID: jobID}).First(&plan).Error; err != nil {
		return nil, fmt.Errorf("unable to get runner job plan: %w", err)
	}

	compositePlan, _ := plan.GetCompositePlan(ctx, a.cfg.BlobReadEnabled)
	if !compositePlan.IsEmpty() {
		return compositePlan, nil
	}
	job, err := a.getJob(ctx, jobID)
	if err != nil {
		return nil, err
	}
	return plan.DeriveCompositePlan(job)
}

func (a *Activities) CreateJobRegistryCredentials(ctx context.Context, jobID string) (*models.ServiceCreateRunnerJobRegistryCredentialsResponse, error) {
	job, err := a.getJob(ctx, jobID)
	if err != nil {
		return nil, err
	}
	if job.Status != app.RunnerJobStatusInProgress {
		return nil, fmt.Errorf("%w: runner job %s is %s", ErrJobNotInProgress, job.ID, job.Status)
	}
	if a.cfg.IsGCP() && !a.cfg.EmbeddedRegistryEnabled {
		return nil, fmt.Errorf("control-plane job registry credentials are not supported on GCP")
	}
	compositePlan, err := a.storedCompositePlan(ctx, jobID)
	if err != nil {
		return nil, err
	}
	cred, err := a.orgRegistry.MintForJob(ctx, job, compositePlan)
	if err != nil {
		return nil, fmt.Errorf("unable to mint registry credentials for job %s: %w", job.ID, err)
	}

	if a.cfg.IsGCP() && cred.Username != ociregistrytoken.Username {
		return nil, fmt.Errorf("control-plane job registry credentials are not supported on GCP")
	}

	a.l.Info("minted control-plane job registry credentials",
		zap.String("runner_job.id", job.ID),
		zap.String("runner_job.type", string(job.Type)),
		zap.String("app.id", cred.AppID),
		zap.Bool("push", cred.Push),
	)
	return &models.ServiceCreateRunnerJobRegistryCredentialsResponse{
		Username:      cred.Username,
		Password:      cred.Password,
		ServerAddress: cred.ServerAddress,
		Repository:    cred.Repository,
	}, nil
}

func (a *Activities) UpdateJobExecution(ctx context.Context, jobID, executionID string, req *models.ServiceUpdateRunnerJobExecutionRequest) (*models.AppRunnerJobExecution, error) {
	var execution app.RunnerJobExecution
	requestedStatus := app.RunnerJobExecutionStatus(req.Status)
	if err := a.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var job app.RunnerJob
		if err := tx.
			Scopes(scopes.WithDisableViews).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Where(&app.RunnerJob{ID: jobID}).
			First(&job).Error; err != nil {
			return fmt.Errorf("unable to get runner job: %w", err)
		}
		if err := tx.
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Where(&app.RunnerJobExecution{ID: executionID, RunnerJobID: jobID}).
			First(&execution).Error; err != nil {
			return fmt.Errorf("unable to get runner job execution: %w", err)
		}
		if !execution.Status.IsRunning() {
			return nil
		}

		effectiveStatus := requestedStatus
		if job.Status.IsTerminal() {
			effectiveStatus = executionStatusForJob(job.Status)
		}
		if err := tx.Model(&execution).Update("status", effectiveStatus).Error; err != nil {
			return fmt.Errorf("unable to update runner job execution: %w", err)
		}
		execution.Status = effectiveStatus
		return nil
	}); err != nil {
		return nil, err
	}
	runnerhelpers.AuditJobExecutionResult(ctx, a.db, a.mw, execution.ID, execution.Status, "control_plane")

	description := req.StatusDescription
	if execution.Status != requestedStatus {
		description = string(execution.Status)
	}
	if err := a.reconcileExecutionStatusV2(ctx, &execution, description); err != nil {
		return nil, err
	}
	return toRunnerExecutionModel(&execution), nil
}

func executionStatusForJob(status app.RunnerJobStatus) app.RunnerJobExecutionStatus {
	switch status {
	case app.RunnerJobStatusFinished:
		return app.RunnerJobExecutionStatusFinished
	case app.RunnerJobStatusTimedOut:
		return app.RunnerJobExecutionStatusTimedOut
	case app.RunnerJobStatusCancelled:
		return app.RunnerJobExecutionStatusCancelled
	case app.RunnerJobStatusNotAttempted:
		return app.RunnerJobExecutionStatusNotAttempted
	default:
		return app.RunnerJobExecutionStatusFailed
	}
}

func (a *Activities) reconcileExecutionStatusV2(ctx context.Context, execution *app.RunnerJobExecution, description string) error {
	if execution.StatusV2.Status == app.Status(execution.Status) {
		return nil
	}
	if description == "" {
		description = string(execution.Status)
	}
	if err := a.statusActivities.UpdateRunnerJobExecutionStatusV2(ctx, statusactivities.UpdateRunnerJobExecutionStatusV2Request{
		RunnerJobExecutionID: execution.ID,
		Status:               execution.Status,
		StatusDescription:    truncateStatusDescription(description),
	}); err != nil {
		return fmt.Errorf("unable to update runner job execution status history: %w", err)
	}
	return nil
}

func (a *Activities) CreateJobExecutionResult(ctx context.Context, jobID, executionID string, req *models.ServiceCreateRunnerJobExecutionResultRequest) (*models.AppRunnerJobExecutionResult, error) {
	job, err := a.getJob(ctx, jobID)
	if err != nil {
		return nil, err
	}
	ctx = cctx.SetOrgIDContext(ctx, job.OrgID)
	ctx = cctx.SetAccountIDContext(ctx, job.CreatedByID)

	metadata := req.SourceIdentity
	if req.SourceCapture != nil {
		metadata = req.SourceCapture
	}
	var identity *sourceidentity.Identity
	if metadata != nil {
		data, err := json.Marshal(metadata)
		if err != nil {
			return nil, err
		}
		if err := json.Unmarshal(data, &identity); err != nil {
			return nil, err
		}
	}
	if req.SourceCapture != nil {
		if err := runnerhelpers.ClaimBuildSource(ctx, a.db, job, executionID, identity); err != nil {
			return nil, err
		}
		return &models.AppRunnerJobExecutionResult{}, nil
	}
	var reads *sourceidentity.Reads
	if req.SourceReads != nil {
		reads = &sourceidentity.Reads{Read: req.SourceReads.Read, Stat: req.SourceReads.Stat}
	}
	source := &app.ComponentBuild{
		SourceIdentity: buildsource.ReportedSource(ctx, a.db, a.vcsHelpers, a.l, job, req.Success, identity, reads), SourceRef: req.SourceRef, SourceImage: req.SourceImage,
		ResolvedTag: req.ResolvedTag, SourceDigest: req.SourceDigest, SourceMediaType: req.SourceMediaType,
		NoOp: req.NoOp,
	}
	if req.ResolvedAt != "" {
		parsed, err := time.Parse(time.RFC3339Nano, req.ResolvedAt)
		if err != nil {
			return nil, fmt.Errorf("unable to parse resolved_at: %w", err)
		}
		source.ResolvedAt = &parsed
	}

	resolveProvider := func() errparse.Provider {
		return errparse.ResolveRunnerJobProvider(ctx, a.db, job)
	}
	compositeError, err := errparse.ParseRunnerJobResult(req.Success, req.ErrorMetadata, job, resolveProvider)
	if err != nil {
		a.l.Warn("unable to build composite error; omitting enrichment",
			zap.String("runner_job_id", job.ID),
			zap.Error(err))
	}
	result := app.RunnerJobExecutionResult{
		OrgID:                job.OrgID,
		RunnerJobExecutionID: executionID,
		Success:              req.Success,
		Contents:             req.Contents,
		ErrorCode:            int(req.ErrorCode),
		ErrorMetadata:        redactedStringMapToHstore(req.ErrorMetadata),
		CompositeError:       compositeError,
	}
	if req.ContentsCompressed != "" {
		contents, err := base64.URLEncoding.DecodeString(req.ContentsCompressed)
		if err != nil {
			return nil, fmt.Errorf("unable to decode compressed contents: %w", err)
		}
		result.ContentsGzip = contents
	}
	if req.ContentsDisplayCompressed != "" {
		contents, err := base64.URLEncoding.DecodeString(req.ContentsDisplayCompressed)
		if err != nil {
			return nil, fmt.Errorf("unable to decode compressed contents display: %w", err)
		}
		result.ContentsDisplayGzip = contents
	}
	if req.ContentsDisplay != nil {
		byts, err := json.Marshal(req.ContentsDisplay)
		if err != nil {
			return nil, fmt.Errorf("unable to marshal contents display: %w", err)
		}
		result.ContentsDisplay = byts
	}

	persisted, created, err := runnerhelpers.PersistBuildResult(ctx, a.db, job, &result, source)
	if err != nil {
		return nil, err
	}
	if created && !req.Success {
		matched := "miss"
		if result.CompositeError != nil && result.CompositeError.Type != "" {
			matched = string(result.CompositeError.Type)
		}
		tool := string(errparse.ToolForRunnerJob(job))
		if tool == "" {
			tool = "unknown"
		}
		group := string(job.Group)
		if group == "" {
			group = "unknown"
		}
		a.mw.Incr("runner.composite_error_parse", []string{"tool:" + tool, "group:" + group, "matched_type:" + matched})
	}

	if created {
		a.refreshOwnerCompositeError(ctx, job, result.CompositeError)
	}

	return &models.AppRunnerJobExecutionResult{ID: persisted.ID, Success: persisted.Success}, nil
}

func (a *Activities) refreshOwnerCompositeError(ctx context.Context, job *app.RunnerJob, compositeError any) {
	if job.OwnerID == "" {
		return
	}

	var res *gorm.DB
	switch job.OwnerType {
	case "install_deploys":
		res = a.db.WithContext(ctx).Model(&app.InstallDeploy{ID: job.OwnerID}).Update("composite_error", compositeError)
	case "install_sandbox_runs":
		res = a.db.WithContext(ctx).Model(&app.InstallSandboxRun{ID: job.OwnerID}).Update("composite_error", compositeError)
	default:
		return
	}
	if res.Error != nil {
		a.l.Warn("unable to refresh owner composite error", zap.String("owner_type", job.OwnerType), zap.String("owner_id", job.OwnerID), zap.Error(res.Error))
	}
}

func (a *Activities) CreateJobExecutionOutputs(ctx context.Context, jobID, executionID string, req *models.ServiceCreateRunnerJobExecutionOutputsRequest) (*models.AppRunnerJobExecutionOutputs, error) {
	job, err := a.getJob(ctx, jobID)
	if err != nil {
		return nil, err
	}
	ctx = cctx.SetOrgIDContext(ctx, job.OrgID)
	ctx = cctx.SetAccountIDContext(ctx, job.CreatedByID)
	ctx = blobstore.WithBlobWriteEnabled(ctx, true)
	byts, err := json.Marshal(req.Outputs)
	if err != nil {
		return nil, fmt.Errorf("unable to marshal outputs: %w", err)
	}
	outputs := app.RunnerJobExecutionOutputs{OrgID: job.OrgID, RunnerJobExecutionID: executionID, Outputs: byts, OutputsBlob: &blobstore.Blob{}}
	outputs.OutputsBlob.Set(string(byts))

	var existing app.RunnerJobExecutionOutputs
	res := a.db.WithContext(ctx).Where(&app.RunnerJobExecutionOutputs{RunnerJobExecutionID: executionID}).First(&existing)
	if res.Error != nil && res.Error != gorm.ErrRecordNotFound {
		return nil, fmt.Errorf("unable to get existing runner job execution outputs: %w", res.Error)
	}
	if res.Error == gorm.ErrRecordNotFound {
		if err := a.db.WithContext(ctx).Create(&outputs).Error; err != nil {
			return nil, fmt.Errorf("unable to create runner job execution outputs: %w", err)
		}
		return &models.AppRunnerJobExecutionOutputs{ID: outputs.ID}, nil
	}

	outputsBlob := &blobstore.Blob{}
	outputsBlob.Set(string(byts))
	if err := outputsBlob.BeforeCreate(a.db.WithContext(ctx)); err != nil {
		return nil, fmt.Errorf("unable to write runner job execution outputs blob: %w", err)
	}
	if err := a.db.WithContext(ctx).Model(&existing).Updates(map[string]any{
		"org_id":       outputs.OrgID,
		"outputs":      outputs.Outputs,
		"outputs_blob": outputsBlob,
	}).Error; err != nil {
		return nil, fmt.Errorf("unable to update runner job execution outputs: %w", err)
	}
	return &models.AppRunnerJobExecutionOutputs{ID: existing.ID}, nil
}

func (a *Activities) ensureFailureResult(ctx context.Context, jobID, executionID, message string) error {
	var existing app.RunnerJobExecutionResult
	res := a.db.WithContext(ctx).Where(&app.RunnerJobExecutionResult{RunnerJobExecutionID: executionID}).First(&existing)
	if res.Error == nil {
		return nil
	}
	if res.Error != gorm.ErrRecordNotFound {
		return fmt.Errorf("unable to get existing runner job execution result: %w", res.Error)
	}

	_, err := a.CreateJobExecutionResult(ctx, jobID, executionID, &models.ServiceCreateRunnerJobExecutionResultRequest{
		Success:   false,
		ErrorCode: 0,
		ErrorMetadata: map[string]string{
			"handler":      "control-plane",
			"message":      message,
			"error_output": errcapture.Output(ctx),
		},
	})
	return err
}

func (a *Activities) getJob(ctx context.Context, jobID string) (*app.RunnerJob, error) {
	var job app.RunnerJob
	if err := a.db.WithContext(ctx).Scopes(scopes.WithDisableViews).Where(&app.RunnerJob{ID: jobID}).First(&job).Error; err != nil {
		return nil, fmt.Errorf("unable to get runner job: %w", err)
	}
	return &job, nil
}

func (a *Activities) GetJob(ctx context.Context, jobID string) (*models.AppRunnerJob, error) {
	job, err := a.getJob(ctx, jobID)
	if err != nil {
		return nil, err
	}
	return toRunnerJobModel(job), nil
}

func (a *Activities) updateJob(ctx context.Context, jobID string, status app.RunnerJobStatus, description string) error {
	job, err := a.getJob(ctx, jobID)
	if err != nil {
		return err
	}
	if job.Status.IsTerminal() {
		if job.Status != status {
			description = string(job.Status)
		}
		return a.reconcileJobStatusV2(ctx, job, description)
	}
	res := a.db.WithContext(ctx).
		Model(&app.RunnerJob{}).
		Where(&app.RunnerJob{ID: jobID, Status: job.Status}).
		Updates(app.RunnerJob{Status: status, StatusDescription: description})
	if res.Error != nil {
		return fmt.Errorf("unable to update runner job status: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		job, err = a.getJob(ctx, jobID)
		if err != nil {
			return err
		}
		if job.Status != status {
			description = string(job.Status)
		}
		return a.reconcileJobStatusV2(ctx, job, description)
	}
	if err := a.statusActivities.UpdateRunnerJobStatusV2(ctx, statusactivities.UpdateRunnerJobStatusV2Request{
		RunnerJobID:       jobID,
		Status:            status,
		StatusDescription: truncateStatusDescription(description),
	}); err != nil {
		return fmt.Errorf("unable to update runner job status history: %w", err)
	}
	return nil
}

func (a *Activities) reconcileJobStatusV2(ctx context.Context, job *app.RunnerJob, description string) error {
	if job.StatusV2.Status == app.Status(job.Status) {
		return nil
	}
	if description == "" {
		description = string(job.Status)
	}
	if err := a.statusActivities.UpdateRunnerJobStatusV2(ctx, statusactivities.UpdateRunnerJobStatusV2Request{
		RunnerJobID:       job.ID,
		Status:            job.Status,
		StatusDescription: truncateStatusDescription(description),
	}); err != nil {
		return fmt.Errorf("unable to update runner job status history: %w", err)
	}
	return nil
}

func toRunnerJobModel(job *app.RunnerJob) *models.AppRunnerJob {
	logStreamID := ""
	if job.LogStreamID != nil {
		logStreamID = *job.LogStreamID
	}
	return &models.AppRunnerJob{ID: job.ID, RunnerID: job.RunnerID, OwnerID: job.OwnerID, OwnerType: job.OwnerType, LogStreamID: logStreamID, ExecutionTimeout: int64(job.ExecutionTimeout), Status: models.AppRunnerJobStatus(job.Status), Type: models.AppRunnerJobType(job.Type), Group: models.AppRunnerJobGroup(job.Group), Operation: models.AppRunnerJobOperationType(job.Operation), OrgID: job.OrgID, Metadata: hstoreToMap(job.Metadata)}
}

func toRunnerExecutionModel(execution *app.RunnerJobExecution) *models.AppRunnerJobExecution {
	return &models.AppRunnerJobExecution{ID: execution.ID, RunnerJobID: execution.RunnerJobID, Status: models.AppRunnerJobExecutionStatus(execution.Status), OrgID: execution.OrgID, Metadata: hstoreToMap(execution.Metadata)}
}

func hstoreToMap(h pgtype.Hstore) map[string]string {
	out := map[string]string{}
	for key, val := range h {
		if val != nil {
			out[key] = *val
		}
	}
	return out
}

// redactedStringMapToHstore preserves the raw activity request for parsing and
// returns a sanitized copy for the execution result row.
func redactedStringMapToHstore(in map[string]string) pgtype.Hstore {
	out := pgtype.Hstore{}
	for key, val := range in {
		v := redact.DiagnosticSecrets(val)
		out[key] = &v
	}
	return out
}

const statusDescriptionMaxLen = 2048

func truncateStatusDescription(s string) string {
	if len(s) <= statusDescriptionMaxLen {
		return s
	}
	return s[:statusDescriptionMaxLen] + "…(truncated)"
}

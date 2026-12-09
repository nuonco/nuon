package service

import (
	"fmt"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/go-playground/validator/v10"
	"github.com/hashicorp/golang-lru/v2/expirable"
	"go.opentelemetry.io/otel/metric"
	"go.uber.org/fx"
	"go.uber.org/zap"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/pkg/metrics"
	temporalclient "github.com/nuonco/nuon/pkg/temporal/client"
	"github.com/nuonco/nuon/services/ctl-api/internal"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	installshelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/installs/helpers"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/runners/helpers"
	vcshelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/vcs/helpers"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/account"
	apiPkg "github.com/nuonco/nuon/services/ctl-api/internal/pkg/api"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/require"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/blobstore"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/features"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/heartbeater"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/kafka"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/orgregistry"
	queueclient "github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/client"
	emitterclient "github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/emitter/client"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/telemetrytoken"
)

type Params struct {
	fx.In

	V                    *validator.Validate
	Cfg                  *internal.Config
	DB                   *gorm.DB `name:"psql"`
	CHDB                 *gorm.DB `name:"ch"`
	MW                   metrics.Writer
	MeterProvider        metric.MeterProvider `optional:"true"`
	L                    *zap.Logger
	AccountClient        *account.Client
	Helpers              *helpers.Helpers
	InstallsHelpers      *installshelpers.Helpers
	VcsHelpers           *vcshelpers.Helpers
	EndpointAudit        *apiPkg.EndpointAudit
	RunnerHeartbeatCache *RunnerHeartbeatCache
	Heartbeater          *heartbeater.Heartbeater
	Kafka                *kafka.Producer
	FeaturesClient       *features.Features
	TemporalClient       temporalclient.Client
	RunnerJobWake        *RunnerJobWakeRegistry
	BlobSvc              blobstore.Service
	EmitterClient        *emitterclient.Client
	QueueClient          *queueclient.Client
}

type service struct {
	apiPkg.RouteRegister
	v                      *validator.Validate
	l                      *zap.Logger
	db                     *gorm.DB
	chDB                   *gorm.DB
	mw                     metrics.Writer
	tailMetrics            *runnerJobTailMetrics
	executionResults       metric.Int64Counter
	meterProvider          metric.MeterProvider
	cfg                    *internal.Config
	acctClient             *account.Client
	helpers                *helpers.Helpers
	installsHelpers        *installshelpers.Helpers
	vcsHelpers             *vcshelpers.Helpers
	runnerHeartbeatCache   *RunnerHeartbeatCache
	heartbeater            *heartbeater.Heartbeater
	kafka                  *kafka.Producer
	featuresClient         *features.Features
	temporalClient         temporalclient.Client
	runnerJobWake          *RunnerJobWakeRegistry
	blobSvc                blobstore.Service
	emitterClient          *emitterclient.Client
	queueClient            *queueclient.Client
	telemetryTokenIssuer   *telemetrytoken.Issuer
	telemetryRelayEndpoint string
	orgRegistry            *orgregistry.Client
	// logStreamCache hits in front of getLogStream on the OTLP ingest
	// hot path. The fields the writer reads (OwnerType, ParentLogStreamID)
	// are effectively immutable for the life of the stream, so a 5min TTL
	// trades a 5min staleness window for one fewer Postgres round-trip
	// per OTLP batch.
	logStreamCache *expirable.LRU[string, *app.LogStream]

	// ensuredHealthQueues memoizes which installs this process has reconciled
	// queues for from the component-health ingest path, so installs that
	// predate the health evaluator's queue get it lazily instead of requiring
	// an admin queue migration.
	ensuredHealthQueues sync.Map
}

const (
	logStreamCacheSize = 10_000
	logStreamCacheTTL  = 5 * time.Minute
)

var _ apiPkg.Service = (*service)(nil)

func (s *service) RegisterPublicRoutes(api *gin.Engine) error {
	require.NativeRoute(api, require.Collection(permissions.RunnerJobInspect, s.jobResources)).GET("/v1/runner-jobs", s.ListRunnerJobsCtlAPI)
	jobs := s.jobRoute(api, permissions.RunnerJobInspect)
	jobs.GET("/v1/runner-jobs/:runner_job_id/plan", s.GetRunnerJobPlanPublic)
	jobs.GET("/v1/runner-jobs/:runner_job_id/composite-plan", s.GetRunnerJobCompositePlanPublic)
	s.jobRoute(api, permissions.RunnerJobCancel).POST("/v1/runner-jobs/:runner_job_id/cancel", s.CancelRunnerJob)
	jobs.GET("/v1/runner-jobs/:runner_job_id", s.GetRunnerJobPublic)

	runners := s.runnerRoute(api, permissions.RunnerInspect).Group("/v1/runners/:runner_id")
	{
		runners.GET("", s.GetRunnerCtlAPI)
		runners.GET("/connected", s.GetRunnerConnectStatus)
		require.NativeRoute(runners, require.Collection(permissions.RunnerJobInspect, s.jobResources)).GET("/jobs", s.GetRunnerJobsCtlAPI)
		runners.GET("/recent-health-checks", s.GetRunnerRecentHealthChecks)
		runners.GET("/latest-heart-beat", s.GetRunnerLatestHeartBeat)
		runners.GET("/heart-beats/latest", s.GetLatestRunnerHeartBeatFromView)
		runners.GET("/card-details", s.GetRunnerCardDetails)

		runners.GET("/processes", s.ListRunnerProcesses)
		runners.GET("/processes/current", s.GetCurrentRunnerProcesses)
		runners.GET("/processes/:process_id", s.GetRunnerProcessPublic)
		runners.GET("/processes/:process_id/heart-beats/latest", s.GetProcessLatestHeartBeat)

		runners.GET("/settings", s.GetRunnerSettingsPublic)
	}
	control := s.runnerRoute(api, permissions.RunnerControl).Group("/v1/runners/:runner_id")
	control.POST("/processes/:process_id/shutdown", s.ShutdownRunnerProcess)
	control.POST("/graceful-shutdown", s.GracefulShutDown)
	control.POST("/force-shutdown", s.ForceShutDown)
	control.POST("/mng/shutdown-vm", s.MngVMShutDown)
	control.POST("/mng/shutdown", s.MngShutDown)
	control.POST("/mng/update", s.MngUpdate)
	control.POST("/mng/restart", s.MngRestart)
	s.runnerRoute(api, permissions.RunnerTokensPrune).POST("/v1/runners/:runner_id/prune-tokens", s.PruneTokens)
	s.runnerRoute(api, permissions.RunnerSettingsUpdate).PATCH("/v1/runners/:runner_id/settings", s.UpdateRunnerSettings)

	tfWorkspacePath := "/v1/terraform-workspaces"
	stateRead := s.workspaceRoute(api, permissions.TerraformRead)
	require.NativeRoute(api, require.Collection(permissions.TerraformRead, s.workspaceResources)).GET(tfWorkspacePath, s.GetTerraformWorkspacesPublic)
	stateRead.GET(tfWorkspacePath+"/:workspace_id", s.GetTerraformWorkpace)
	s.createWorkspaceRoute(api).POST(tfWorkspacePath, s.CreateTerraformWorkspaceV2)
	s.workspaceRoute(api, permissions.TerraformDelete).DELETE(tfWorkspacePath+"/:workspace_id", s.DeleteTerraformWorkpace)
	stateRead.GET(tfWorkspacePath+"/:workspace_id/lock", s.GetTerraformWorkspaceLock)
	s.workspaceRoute(api, permissions.TerraformLock).POST(tfWorkspacePath+"/:workspace_id/lock", s.LockTerraformWorkspace)
	s.workspaceRoute(api, permissions.TerraformLock).POST(tfWorkspacePath+"/:workspace_id/unlock", s.UnlockTerraformWorkspace)
	stateRead.GET(tfWorkspacePath+"/:workspace_id/states", s.GetTerraformWorkspaceStatesV2)
	stateRead.GET(tfWorkspacePath+"/:workspace_id/states/:state_id", s.GetTerraformWorkspaceStateByIDV2)
	stateRead.GET(tfWorkspacePath+"/:workspace_id/states/:state_id/resources", s.GetTerraformWorkspaceStateResourcesV2)

	stateRead.GET(tfWorkspacePath+"/:workspace_id/state-json", s.GetTerraformWorkspaceStatesJSONV2)
	stateRead.GET(tfWorkspacePath+"/:workspace_id/state-json/:state_id", s.GetTerraformWorkspaceStatesJSONByIDV2)
	stateRead.GET(tfWorkspacePath+"/:workspace_id/state-json/:state_id/raw", s.GetWorkspaceStateJSONRawByID)
	stateRead.GET(tfWorkspacePath+"/:workspace_id/state-json/:state_id/resources", s.GetTerraformWorkspaceStateResourcesV2)

	s.POST(s.createWorkspaceRoute(api), "/v1/terraform-workspace", s.CreateTerraformWorkspace, apiPkg.APIContextTypePublic, true)
	s.GET(stateRead, "/v1/runners/terraform-workspace/:workspace_id/states", s.GetTerraformWorkspaceStates, apiPkg.APIContextTypePublic, true)
	s.GET(stateRead, "/v1/runners/terraform-workspace/:workspace_id/states/:state_id", s.GetTerraformWorkspaceStateByID, apiPkg.APIContextTypePublic, true)
	s.GET(stateRead, "/v1/runners/terraform-workspace/:workspace_id/states/:state_id/resources", s.GetTerraformWorkspaceStateResources, apiPkg.APIContextTypePublic, true)

	s.GET(stateRead, "/v1/runners/terraform-workspace/:workspace_id/state-json", s.GetTerraformWorkspaceStatesJSON, apiPkg.APIContextTypePublic, true)
	s.GET(stateRead, "/v1/runners/terraform-workspace/:workspace_id/state-json/:state_id", s.GetTerraformWorkspaceStatesJSONByID, apiPkg.APIContextTypePublic, true)
	s.GET(stateRead, "/v1/runners/terraform-workspace/:workspace_id/state-json/:state_id/raw", s.GetWorkspaceStateJSONRawByID, apiPkg.APIContextTypePublic, true)
	s.GET(stateRead, "/v1/runners/terraform-workspace/:workspace_id/state-json/:state_id/resources", s.GetTerraformWorkspaceStateResources, apiPkg.APIContextTypePublic, true)

	tfBackendPath := "/v1/terraform-backend"
	stateRead.GET(tfBackendPath, s.GetTerraformCurrentStateData)
	s.workspaceRoute(api, permissions.TerraformStateWrite).POST(tfBackendPath, s.UpdateTerraformState)

	logs := s.logRoute(api)
	logs.GET("/v1/log-streams/:log_stream_id/logs", s.LogStreamReadLogs)
	logs.GET("/v1/log-streams/:log_stream_id/logs/tail", s.LogStreamTailLogs)
	logs.GET("/v1/log-streams/:log_stream_id/spans", s.LogStreamReadSpans)
	logs.GET("/v1/log-streams/:log_stream_id", s.GetLogStream)

	return nil
}

func (s *service) RegisterInternalRoutes(api *gin.Engine) error {
	// runners
	runners := api.Group("/v1/runners")
	{
		runners.GET("", s.AdminGetAllRunners)
		runners.GET("/details", s.AdminListRunnersDetails)
		runners.POST("/restart", s.AdminRestartRunners)
		runners.POST("/shutdown-processes", s.AdminShutdownAllRunnerProcesses)
		runners.POST("/update-health-check-cron", s.AdminUpdateHealthCheckCron)
		runners.POST("/migrate-cron-emitters", s.AdminMigrateCronEmitters)
		runners.POST("/toggle-cron-emitters", s.AdminToggleCronEmitters)
		runners.POST("/revoke-unused-tokens", s.AdminRevokeUnusedTokens)

		// sandbox management
		runners.GET("/sandbox", s.AdminListSandboxRunners)
		runners.GET("/sandbox/templates", s.AdminGetSandboxTemplates)

		// runner-specific operations
		runner := runners.Group("/:runner_id")
		{
			runner.GET("", s.AdminGetRunner)

			// runner settings
			runner.GET("/settings", s.AdminGetRunnerSettings)
			runner.PATCH("/settings", s.AdminUpdateRunnerSettings)

			runner.POST("/delete", s.AdminDeleteRunner)
			runner.POST("/force-delete", s.AdminForceDeleteRunner)
			runner.POST("/restart", s.RestartRunner)
			runner.POST("/offline-check", s.AdminOfflineCheck)

			// service account management
			runner.POST("/service-account-token", s.AdminCreateRunnerServiceAccountToken)
			runner.POST("/invalidate-service-account-token", s.AdminInvalidateRunnerServiceAccountToken)
			s.POST(runner, "/extend-service-account-token", s.AdminExtendRunnerServiceAccountToken, apiPkg.APIContextTypeInternal, true)
			runner.GET("/service-account", s.AdminGetRunnerServiceAccount)
			runner.POST("/revoke-unused-tokens", s.AdminRevokeRunnerUnusedTokens)

			// job management
			runner.POST("/flush-orphaned-jobs", s.AdminFlushOrphanedJobs)
			runner.GET("/jobs/queue", s.AdminGetRunnerJobsQueue)

			// runner processes
			runner.GET("/processes", s.AdminListRunnerProcesses)
			runner.GET("/processes/:process_id", s.AdminGetRunnerProcess)
			runner.POST("/processes/:process_id/shutdown", s.AdminShutdownRunnerProcess)

			// trigger specific jobs
			runner.POST("/graceful-shutdown", s.AdminGracefulShutDown)
			runner.POST("/force-shutdown", s.AdminForceShutDown)
			runner.POST("/mng/shutdown-vm", s.AdminMngVMShutDown)
			runner.POST("/noop-job", s.AdminCreateNoopJob)
			runner.POST("/health-check-job", s.AdminCreateHealthCheck)

			// sandbox config management
			runner.GET("/sandbox-configs", s.AdminGetSandboxConfigs)
			runner.PUT("/sandbox-configs", s.AdminUpsertSandboxConfig)
			runner.DELETE("/sandbox-configs/:config_id", s.AdminDeleteSandboxConfig)
			runner.POST("/sandbox-configs/reset", s.AdminResetSandboxConfigs)
			runner.GET("/sandbox-jobs", s.AdminListSandboxJobs)
		}
	}

	// sandbox mode management
	sandboxMode := api.Group("/v1/sandbox-mode")
	{
		signals := sandboxMode.Group("/signals")
		signals.GET("", s.AdminListSandboxSignalConfigs)
		signals.GET("/types", s.AdminListSignalTypes)
		signals.PUT("/:signal_type", s.AdminUpsertSandboxSignalConfig)
		signals.DELETE("/:signal_type", s.AdminDeleteSandboxSignalConfig)
		signals.POST("/reset", s.AdminResetSandboxSignalConfigs)
		signals.POST("/disable-all", s.AdminDisableAllSandboxSignalConfigs)

		runnerJobs := sandboxMode.Group("/runner-jobs")
		runnerJobs.GET("", s.AdminListAllSandboxConfigs)
		runnerJobs.PUT("/:job_type", s.AdminUpsertSandboxConfig)
		runnerJobs.POST("/disable-all", s.AdminDisableAllSandboxConfigs)
	}

	// org-wide runner settings
	orgs := api.Group("/v1/orgs/:org_id")
	{
		orgs.PATCH("/runner-settings", s.AdminUpdateOrgRunnerSettings)
	}

	// runner groups
	runnerGroups := api.Group("/v1/runner-groups/:runner_group_id")
	{
		runnerGroups.GET("", s.AdminGetRunnerGroup)
	}

	// runner job management
	runnerJobs := api.Group("/v1/runner-jobs/:runner_job_id")
	{
		runnerJobs.POST("/cancel", s.AdminCancelRunnerJob)
		runnerJobs.GET("", s.AdminGetRunnerJob)
	}

	// otel admin endpoints
	logStreams := api.Group("/v1/log-streams/:log_stream_id")
	{
		logStreams.GET("/logs", s.AdminGetLogStreamLogs)
		logStreams.GET("", s.AdminGetLogStream)
	}

	// install runners
	installs := api.Group("/v1/installs/:install_id")
	{
		installs.POST("/runners/shutdown-job", s.AdminCreateInstallRunnerqShutDownJob)
	}

	// terraform workspace management
	workspaces := api.Group("/v1/terraform-workspaces/:workspace_id")
	{
		workspaces.POST("/lock", s.AdminLockWorkspace)
		workspaces.POST("/unlock", s.AdminUnlockWorkspace)
	}

	return nil
}

func (s *service) RegisterRunnerRoutes(api *gin.Engine) error {
	s.tailMetrics = newRunnerJobTailMetrics(s.meterProvider)
	s.executionResults = newRunnerJobExecutionResults(s.meterProvider)
	s.runnerTelemetryRoute(api).POST("/v1/telemetry/access-token", s.CreateTelemetryAccessToken)

	runners := api.Group("/v1/runners/:runner_id")
	runnerRoutes := s.runnerRoute(runners, permissions.RunnerInspect)
	health := s.runnerRoute(runners, permissions.RunnerHealthReport)
	health.POST("/health-checks", s.CreateRunnerHealthCheck)
	health.POST("/heart-beats", s.CreateRunnerHeartBeat)
	componentHealth := s.runnerRoute(runners, permissions.RunnerComponentHealthReport)
	componentHealth.POST("/component-health", s.CreateComponentHealth)
	componentHealth.PUT("/component-health-context", s.PutComponentHealthContext)
	componentRead := s.runnerRoute(runners, permissions.RunnerComponentHealthRead)
	componentRead.GET("/install-components", s.GetRunnerInstallComponents)
	componentRead.GET("/component-health-context", s.GetComponentHealthContext)
	runnerRoutes.GET("", s.GetRunner)
	queue := s.runnerRoute(runners, permissions.RunnerQueueRead)
	queue.GET("/jobs", s.GetRunnerJobs)
	queue.GET("/jobs/tail", s.TailRunnerJobs)
	runnerRoutes.GET("/settings", s.GetRunnerSettings)
	runners.GET("/public-settings", s.GetRunnerPublicSettings)
	telemetry := s.runnerRoute(runners, permissions.RunnerTelemetryWrite)
	telemetry.POST("/traces", s.OtelWriteTraces)
	telemetry.POST("/metrics", s.OtelWriteMetrics)
	s.workloadJobRoute(runners, permissions.RunnerJobClaim).POST("/jobs/:job_id/token", s.ClaimRunnerJobToken)
	jobByRunner := s.workloadJobRoute(runners, permissions.RunnerJobInspect)
	jobByRunner.GET("/jobs/:job_id", s.GetRunnerJobV2)
	s.workloadJobRoute(runners, permissions.RunnerJobPlanRead).GET("/jobs/:job_id/plan", s.GetRunnerJobPlanV2)
	s.workloadJobRoute(runners, permissions.RunnerJobReport).PATCH("/jobs/:job_id", s.UpdateRunnerJobV2)

	// sandbox configs — job token may load these during exec
	sandboxConfigs := s.runnerRoute(runners, permissions.RunnerSandboxConfigRead)
	sandboxConfigs.GET("/sandbox-configs", s.GetRunnerSandboxConfigs)
	sandboxConfigs.GET("/sandbox-config", s.GetRunnerSandboxConfig)

	// runner process lifecycle
	processes := s.runnerRoute(runners, permissions.RunnerProcessReport)
	processes.POST("/processes", s.CreateRunnerProcess)
	runnerRoutes.GET("/processes/:process_id", s.GetRunnerProcess)
	processes.PATCH("/processes/:process_id", s.UpdateRunnerProcess)
	// When public, omit native admission so unauthenticated upgrade-path
	// runners can poll; public middleware allowlists the path when the flag is on.
	// cfg may be nil in route-registration tests that construct a bare service.
	if s.cfg != nil && s.cfg.PublicRunnerProcessShutdowns {
		runners.GET("/processes/:process_id/shutdowns", s.GetRunnerProcessShutdowns)
	} else {
		runnerRoutes.GET("/processes/:process_id/shutdowns", s.GetRunnerProcessShutdowns)
	}
	processes.POST("/processes/:process_id/shutdowns/:shutdown_id/complete", s.CompleteRunnerProcessShutdown)
	processes.POST("/processes/:process_id/terminating", s.ReportRunnerProcessTerminating)

	jobRoutes := s.workloadJobRoute(api, permissions.RunnerJobInspect)
	jobRoutes.GET("/v1/runner-jobs/:runner_job_id", s.GetRunnerJob)
	plans := s.workloadJobRoute(api, permissions.RunnerJobPlanRead)
	plans.GET("/v1/runner-jobs/:runner_job_id/plan", s.GetRunnerJobPlan)
	plans.GET("/v1/runner-jobs/:runner_job_id/composite-plan", s.GetRunnerJobCompositePlan)
	plans.POST("/v1/runner-jobs/:runner_job_id/registry-credentials", s.CreateRunnerJobRegistryCredentials)
	jobRoutes.GET("/v1/runner-jobs/:runner_job_id/executions", s.GetRunnerJobExecutions)
	jobRoutes.GET("/v1/runner-jobs/:runner_job_id/executions/:runner_job_execution_id", s.GetRunnerJobExecution)
	reports := s.workloadJobRoute(api, permissions.RunnerJobReport)
	reports.PATCH("/v1/runner-jobs/:runner_job_id", s.UpdateRunnerJob)
	reports.POST("/v1/runner-jobs/:runner_job_id/executions", s.CreateRunnerJobExecution)
	reports.PATCH("/v1/runner-jobs/:runner_job_id/executions/:runner_job_execution_id", s.UpdateRunnerJobExecution)
	reports.POST("/v1/runner-jobs/:runner_job_id/executions/:runner_job_execution_id/result", s.CreateRunnerJobExecutionResult)
	reports.POST("/v1/runner-jobs/:runner_job_id/executions/:runner_job_execution_id/outputs", s.CreateRunnerJobExecutionOutputs)
	s.EndpointAudit.Add("GET", string(apiPkg.APIContextTypeRunner), "/v1/runner-jobs/:runner_job_id")
	s.EndpointAudit.Add("PATCH", string(apiPkg.APIContextTypeRunner), "/v1/runner-jobs/:runner_job_id")
	s.EndpointAudit.Add("GET", string(apiPkg.APIContextTypeRunner), "/v1/runner-jobs/:runner_job_id/plan")

	// Terraform backend
	s.workspaceRoute(api, permissions.TerraformRead).GET("/v1/terraform-backend", s.GetTerraformCurrentStateData)
	s.workspaceRoute(api, permissions.TerraformStateWrite).POST("/v1/terraform-backend", s.UpdateTerraformState)
	s.workspaceRoute(api, permissions.TerraformStateDelete).DELETE("/v1/terraform-backend", s.DeleteTerraformState)

	// pulumi state
	s.workspaceRoute(api, permissions.TerraformRead).GET("/v1/runners/pulumi-state/:workspace_id", s.GetPulumiState)
	s.workspaceRoute(api, permissions.TerraformStateWrite).POST("/v1/runners/pulumi-state/:workspace_id", s.UpdatePulumiState)

	// terraform workspaces
	require.NativeRoute(api, require.Collection(permissions.TerraformRead, s.workspaceResources)).GET("/v1/terraform-workspaces", s.GetTerraformWorkspacesPublic)
	s.createWorkspaceRoute(api).POST("/v1/terraform-workspaces", s.CreateTerraformWorkspace)
	s.workspaceRoute(api, permissions.TerraformRead).GET("/v1/terraform-workspaces/:workspace_id", s.GetTerraformWorkpace)
	s.workspaceRoute(api, permissions.TerraformDelete).DELETE("/v1/terraform-workspaces/:workspace_id", s.DeleteTerraformWorkpace)
	s.workspaceRoute(api, permissions.TerraformLock).POST("/v1/terraform-workspaces/:workspace_id/lock", s.LockTerraformWorkspace)
	s.workspaceRoute(api, permissions.TerraformLock).POST("/v1/terraform-workspaces/:workspace_id/unlock", s.UnlockTerraformWorkspace)
	// terraform state json
	s.workspaceRoute(api, permissions.TerraformStateWrite).POST("/v1/terraform-workspaces/:workspace_id/state-json", s.UpdateTerraformWorkspaceStateJSON)
	s.workspaceRoute(api, permissions.TerraformStateDelete).DELETE("/v1/terraform-workspaces/:workspace_id/states", s.DeleteTerraformWorkspaceStateJSON)

	// helm release api
	helmReleasePath := "/v1/helm-releases/:helm_chart_id/releases/"
	helmRead := s.helmRoute(api, permissions.HelmReleaseRead)
	helmRead.GET(helmReleasePath+":namespace", s.GetHelmReleases)
	helmRead.GET(helmReleasePath+":namespace/:key", s.GetHelmRelease)
	helmRead.GET(helmReleasePath+":namespace/query", s.QueryHelmRelease)
	s.helmRoute(api, permissions.HelmReleaseWrite).POST(helmReleasePath+":namespace/:key", s.CreateHelmRelease)
	s.helmRoute(api, permissions.HelmReleaseWrite).PUT(helmReleasePath+":namespace/:key", s.UpdateHelmRelease)
	s.helmRoute(api, permissions.HelmReleaseDelete).DELETE(helmReleasePath+":namespace/:key", s.DeleteHelmRelease)

	// TODO(jm): these will be moved to the otel namespace
	s.workloadLogRoute(api).POST("/v1/log-streams/:log_stream_id/logs", s.LogStreamWriteLogs)

	// installs
	installs := s.executionInstallRoute(api).Group("/v1/installs")
	installs.GET("/:install_id/:component_id/last-active-plan", s.GetInstallComponenetLastActivePlan)

	return nil
}

func (s *service) RegisterAuthRoutes(api *gin.Engine) error {
	return nil
}

func (s *service) RegisterAdminDashboardRoutes(api *gin.Engine) error {
	return nil
}

func New(params Params) (*service, error) {
	telemetryTokenIssuer, err := telemetrytoken.New(params.Cfg)
	if err != nil {
		return nil, fmt.Errorf("initialize telemetry token issuer: %w", err)
	}
	telemetryRelayEndpoint, err := newTelemetryRelayEndpoint(params.Cfg, telemetryTokenIssuer)
	if err != nil {
		return nil, fmt.Errorf("invalid telemetry relay configuration: %w", err)
	}

	return &service{
		RouteRegister: apiPkg.RouteRegister{
			EndpointAudit: params.EndpointAudit,
		},
		cfg:                    params.Cfg,
		l:                      params.L,
		v:                      params.V,
		db:                     params.DB,
		chDB:                   params.CHDB,
		mw:                     params.MW,
		meterProvider:          params.MeterProvider,
		acctClient:             params.AccountClient,
		helpers:                params.Helpers,
		installsHelpers:        params.InstallsHelpers,
		vcsHelpers:             params.VcsHelpers,
		runnerHeartbeatCache:   params.RunnerHeartbeatCache,
		heartbeater:            params.Heartbeater,
		kafka:                  params.Kafka,
		featuresClient:         params.FeaturesClient,
		temporalClient:         params.TemporalClient,
		runnerJobWake:          params.RunnerJobWake,
		blobSvc:                params.BlobSvc,
		emitterClient:          params.EmitterClient,
		queueClient:            params.QueueClient,
		telemetryTokenIssuer:   telemetryTokenIssuer,
		telemetryRelayEndpoint: telemetryRelayEndpoint,
		orgRegistry:            orgregistry.New(params.V, params.DB, params.Cfg),
		logStreamCache:         expirable.NewLRU[string, *app.LogStream](logStreamCacheSize, nil, logStreamCacheTTL),
	}, nil
}

func (s *service) RegisterSlackRoutes(api *gin.Engine) error {
	return nil
}

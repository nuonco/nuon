package service

import (
	"context"
	"fmt"

	"github.com/gin-gonic/gin"
	"github.com/go-playground/validator/v10"
	"go.uber.org/fx"
	"go.uber.org/zap"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/pkg/metrics"
	"github.com/nuonco/nuon/services/ctl-api/internal"
	cloudconnections "github.com/nuonco/nuon/services/ctl-api/internal/app/cloud-connections"
	componenthelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/components/helpers"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/installs/helpers"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/installs/helpers/syncstatus"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/api"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/audit"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/require"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/awsmarketplace"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/blobstore"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/features"
	flowclient "github.com/nuonco/nuon/services/ctl-api/internal/pkg/flow/client"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/oidcissuer"
	queueclient "github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/client"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/telemetrytoken"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/workloadjwt"

	accountshelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/accounts/helpers"
	actionshelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/actions/helpers"
	appshelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/apps/helpers"
	orgshelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/orgs/helpers"
	runnershelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/runners/helpers"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/account"
)

type Params struct {
	fx.In

	V                *validator.Validate
	L                *zap.Logger
	DB               *gorm.DB `name:"psql"`
	CHDB             *gorm.DB `name:"ch"`
	MW               metrics.Writer
	Cfg              *internal.Config
	ComponentHelpers *componenthelpers.Helpers
	Helpers          *helpers.Helpers
	AccountsHelpers  *accountshelpers.Helpers
	AcctClient       *account.Client
	AppsHelpers      *appshelpers.Helpers
	OrgsHelpers      *orgshelpers.Helpers
	RunnersHelpers   *runnershelpers.Helpers
	ActionsHelpers   *actionshelpers.Helpers
	FeaturesClient   *features.Features
	QueueClient      *queueclient.Client
	FlowsClient      *flowclient.Client
	BlobService      blobstore.Service
	Audit            *audit.Emitter
	EndpointAudit    *api.EndpointAudit
}

type service struct {
	api.RouteRegister
	v                    *validator.Validate
	l                    *zap.Logger
	db                   *gorm.DB
	chDB                 *gorm.DB
	mw                   metrics.Writer
	cfg                  *internal.Config
	componentHelpers     *componenthelpers.Helpers
	helpers              *helpers.Helpers
	syncStatus           *syncstatus.Helpers
	accountsHelpers      *accountshelpers.Helpers
	acctClient           *account.Client
	appsHelpers          *appshelpers.Helpers
	orgsHelpers          *orgshelpers.Helpers
	runnersHelpers       *runnershelpers.Helpers
	actionsHelpers       *actionshelpers.Helpers
	featuresClient       *features.Features
	queueClient          *queueclient.Client
	flowsClient          *flowclient.Client
	blobSvc              blobstore.Service
	audit                *audit.Emitter
	workloadJWT          *workloadjwt.Verifier
	telemetryTokenIssuer *telemetrytoken.Issuer

	cloudConnectionIssuer *oidcissuer.Issuer

	marketplaceSeller func(ctx context.Context, orgID, connectionID string) (awsmarketplace.Seller, error)
}

var _ api.Service = (*service)(nil)

func (s *service) RegisterPublicRoutes(ge *gin.Engine) error {
	s.POST(ge, "/v1/installs/:install_id/phone-home/:phone_home_id", s.InstallPhoneHome, api.APIContextTypePublic, true)
	s.POST(ge, "/v1/installs/:install_id/phone-home/:phone_home_id/deprovision", s.InstallPhoneHomeDeprovision, api.APIContextTypePublic, false)

	ge.POST("/v1/aws-marketplace/agreement-check", s.CheckAWSMarketplaceAgreement)
	ge.POST("/v1/aws-marketplace/events/:connection_id", s.HandleAWSMarketplaceEvent)
	ge.GET("/v1/aws-marketplace/fulfillment", s.AWSMarketplaceFulfillment)
	ge.POST("/v1/aws-marketplace/fulfillment", s.AWSMarketplaceFulfillment)
	ge.GET("/v1/aws-marketplace/launch", s.AWSMarketplaceLaunch)
	ge.POST("/v1/aws-marketplace/launch", s.AWSMarketplaceLaunch)

	org := require.NativeRoute(ge, require.Collection(permissions.InstallReadOp, s.installCollection))

	// get all installs across orgs
	org.GET("/v1/installs", s.GetOrgInstalls)
	org.GET("/v1/installs/label-keys", s.GetInstallLabelKeys)
	org.GET("/v1/installs/health", s.GetInstallsHealth)
	require.NativeRoute(ge, require.Point(permissions.InstallCreate, s.installCreationTarget)).POST("/v1/installs", s.CreateInstallV2)

	// get / create installs for an app
	apps := ge.Group("/v1/apps/:app_id")
	{
		require.NativeRoute(apps, s.appInstallsParent(), require.Collection(permissions.InstallReadOp, s.installCollection)).GET("/installs", s.GetAppInstalls)
		s.POST(require.NativeRoute(apps, require.Point(permissions.InstallCreate, s.installCreationTarget)), "/installs", s.CreateInstall, api.APIContextTypePublic, true) // Deprecated
		require.NativeRoute(apps, require.Point(permissions.MarketplaceSignup, s.installCreationTarget)).POST("/aws-marketplace/enroll", s.EnrollAWSMarketplaceSubscription)
		require.NativeRoute(apps, require.Point(permissions.MarketplaceSignup, s.installCreationTarget)).POST("/aws-marketplace/launch", s.LaunchAWSMarketplaceSubscription)

		require.NativeRoute(apps, s.appInstallsParent(), require.Collection(permissions.InstallReadOp, s.installCollection)).GET("/fleet", s.GetAppFleet)
		require.NativeRoute(apps, s.appInstallsParent(), require.Collection(permissions.InstallReadOp, s.installCollection)).GET("/fleet/resource-distribution", s.GetAppFleetResourceDistribution)
		require.NativeRoute(apps, s.appInstallsParent(), require.Collection(permissions.InstallReadOp, s.installCollection)).GET("/fleet/installs", s.GetAppFleetInstalls)
	}

	// deprecated sandbox run route
	s.GET(require.NativeRoute(ge, require.Point(permissions.InstallHistoryRead, s.installHistoryTarget)), "/v1/installs/sandbox-runs/:run_id", s.GetInstallSandboxRun, api.APIContextTypePublic, true) // Deprecated

	s.POST(require.NativeRoute(ge, require.All(s.installWorkflowRetryRequirements).Describe(workflowDescription(workflowContinue))), "/v1/installs/:install_id/retry-workflow", s.RetryWorkflow, api.APIContextTypePublic, true)
	require.NativeRoute(ge, s.installWorkflowsParent(), require.Collection(permissions.WorkflowRead, s.workflowCollection)).GET("/v1/installs/:install_id/workflows", s.GetWorkflows)

	installs := ge.Group("/v1/installs/:install_id")
	{
		s.installRoute(installs, permissions.InstallReadOp).GET("", s.GetInstall)
		s.installRoute(installs, permissions.InstallConfigure).PATCH("", s.UpdateInstall)
		s.installRoute(installs, permissions.InstallAdminister, permissions.InstallExecute).DELETE("", s.DeleteInstall)
		s.installRoute(installs, permissions.InstallConfigure).POST("/labels", s.AddInstallLabels)
		s.installRoute(installs, permissions.InstallConfigure).DELETE("/labels", s.RemoveInstallLabels)
		s.installRoute(installs, permissions.InstallConfigure).PATCH("/app-branch", s.MoveInstallToAppBranch)
		s.installRoute(installs, permissions.InstallConfigure).GET("/app-branches", s.GetInstallAppBranches)
		s.installRoute(installs, permissions.InstallConfigRead).GET("/input-config", s.GetInstallInputConfig)
		s.installRoute(installs, permissions.InstallExecute).POST("/reprovision", s.ReprovisionInstall)
		s.installRoute(installs, permissions.InstallExecute).POST("/reprovision-stack", s.ReprovisionInstallStack)
		s.installRoute(installs, permissions.InstallExecute).POST("/deprovision", s.DeprovisionInstall)
		s.installRoute(installs, permissions.InstallExecute).POST("/aws-marketplace-deployment-parameters", s.CreateInstallAWSMarketplaceDeploymentParameters)
		s.installRoute(installs, permissions.InstallConfigRead).GET("/aws-marketplace-template", s.GetInstallAWSMarketplaceTemplate)
		s.installRoute(installs, permissions.InstallAdminister).POST("/forget", s.ForgetInstall)

		// install deploys
		s.GET(s.installRoute(installs, permissions.InstallHistoryRead), "/deploys", s.GetInstallDeploys, api.APIContextTypePublic, true)             // Deprecated
		s.POST(s.installRoute(installs, permissions.InstallExecute), "/deploys", s.CreateInstallDeploy, api.APIContextTypePublic, true)              // Deprecated
		s.GET(s.installRoute(installs, permissions.InstallHistoryRead), "/deploys/latest", s.GetInstallLatestDeploy, api.APIContextTypePublic, true) // Deprecated
		s.GET(s.installRoute(installs, permissions.InstallHistoryRead), "/deploys/:deploy_id", s.GetInstallDeploy, api.APIContextTypePublic, true)   // Deprecated
		s.installRoute(installs, permissions.InstallHistoryRead).GET("/components/deploys", s.GetInstallComponentsDeploys)
		s.installRoute(installs, permissions.InstallHistoryRead).GET("/components/:component_id/deploys/:deploy_id", s.GetInstallComponentDeploy)

		// install readme
		s.installRoute(installs, permissions.InstallConfigRead).GET("/readme", s.GetInstallReadme)

		// install drifts
		s.installRoute(installs, permissions.InstallStateRead).GET("/drifted-objects", s.GetDriftedObjects)

		// live component resource explorer
		s.installRoute(installs, permissions.InstallStateRead).GET("/status", s.GetInstallStatus)
		s.installRoute(installs, permissions.InstallStateRead).GET("/resources", s.GetInstallResources)
		s.installRoute(installs, permissions.InstallStateRead).GET("/resources/:resource_id/inputs-drift", s.GetInstallResourceInputsDrift)
		s.installRoute(installs, permissions.InstallStateRead).GET("/resources/:resource_id/outputs-drift", s.GetInstallResourceOutputsDrift)

		// install-level component health rollup
		s.installRoute(installs, permissions.InstallStateRead).GET("/health/timeline", s.GetInstallHealthTimeline)
		s.installRoute(installs, permissions.InstallConfigure).POST("/health/baseline", s.ResetInstallHealthBaseline)
		s.installRoute(installs, permissions.InstallExecute).POST("/health/cluster-access", s.RefreshInstallHealthClusterAccess)

		// install state
		s.installRoute(installs, permissions.InstallStateRead).GET("/state", s.GetInstallState)
		s.installRoute(installs, permissions.InstallStateRead).GET("/state-history", s.GetInstallStateHistory)

		// install dns delegation check
		s.installRoute(installs, permissions.InstallConfigRead).GET("/dns/check", s.CheckInstallDNSDelegation)

		// install sandbox
		s.installRoute(installs, permissions.InstallExecute).POST("/reprovision-sandbox", s.ReprovisionInstallSandbox)
		s.installRoute(installs, permissions.InstallExecute).POST("/deprovision-sandbox", s.DeprovisionInstallSandbox)

		sandboxRuns := s.installRoute(installs, permissions.InstallHistoryRead).Group("/sandbox-runs")
		{
			sandboxRuns.GET("", s.GetInstallSandboxRuns)
			sandboxRuns.GET("/:run_id", s.GetInstallSandboxRunV2)
		}

		// install inputs
		inputs := installs.Group("/inputs")
		{
			s.installRoute(inputs, permissions.InstallConfigRead).GET("", s.GetInstallInputs)
			s.installRoute(inputs, permissions.InstallConfigure).POST("", s.CreateInstallInputs)
			s.installRoute(inputs, permissions.InstallConfigRead).GET("/current", s.GetInstallCurrentInputs)
			s.installRoute(inputs, permissions.InstallConfigure).PATCH("", s.UpdateInstallInputs)
		}

		// install components
		components := installs.Group("/components")
		{
			s.installRoute(components, permissions.InstallReadOp).GET("", s.GetInstallComponents)
			s.installRoute(components, permissions.InstallExecute).POST("/teardown-all", s.TeardownInstallComponents)
			s.installRoute(components, permissions.InstallExecute).POST("/deploy-all", s.DeployInstallComponents)

			component := components.Group("/:component_id")
			{
				s.installRoute(component, permissions.InstallReadOp).GET("", s.GetInstallComponent)
				s.installRoute(component, permissions.InstallExecute).POST("/teardown", s.TeardownInstallComponent)
				s.installRoute(component, permissions.InstallConfigure).POST("/toggle", s.ToggleInstallComponent)
				s.installRoute(component, permissions.InstallAdminister).POST("/forget", s.ForgetInstallComponent)
				s.installRoute(component, permissions.InstallConfigRead).GET("/builds", s.GetInstallComponentBuilds)
				s.installRoute(component, permissions.InstallHistoryRead).GET("/deploys", s.GetInstallComponentDeploys)
				s.installRoute(component, permissions.InstallStateRead).GET("/outputs", s.GetInstallComponentOutputs)
				s.installRoute(component, permissions.InstallHistoryRead).GET("/deploys/latest", s.GetInstallComponentLatestDeploy)
				s.installRoute(component, permissions.InstallExecute).POST("/deploys", s.CreateInstallComponentDeploy)
				s.installRoute(component, permissions.InstallExecute).POST("/recover-helm-release", s.RecoverInstallComponentHelmRelease)

				// component health: gin can't mix wildcard names at the same path
				// depth, so these reuse the ":component_id" node above, but the
				// value they expect is the install_component's own ID (matching
				// the ClickHouse rows), not the catalog component ID the sibling
				// routes above use. The Swagger docs name it install_component_id.
				s.installRoute(component, permissions.InstallStateRead).GET("/health/timeline", s.GetInstallComponentHealthTimeline)
				s.installRoute(component, permissions.InstallStateRead).GET("/health/incident", s.GetInstallComponentHealthIncident)
				s.installRoute(component, permissions.InstallConfigRead).GET("/health/checks", s.GetInstallComponentHealthChecks)
				s.installRoute(component, permissions.InstallConfigure).PUT("/health/checks/:check_name", s.PutInstallComponentHealthCheck)
			}
		}

		// install action workflows
		actions := installs.Group("/actions")
		{
			action := actions.Group("/:action_id")
			{
				s.installRoute(action, permissions.InstallActionRead).GET("/outputs", s.GetInstallActionWorkflowOutputs)
			}
		}

		s.installRoute(installs, permissions.InstallConfigure).POST("/sync-secrets", s.SyncSecrets)
		s.installRoute(installs, permissions.InstallConfigure).POST("/sync-config", s.SyncInstallConfig)

		// install events
		events := s.installRoute(installs, permissions.InstallHistoryRead).Group("/events")
		{
			events.GET("", s.GetInstallEvents)
			events.GET("/:event_id", s.GetInstallEvent)
		}

		// install runner group
		s.installRoute(installs, permissions.InstallReadOp).GET("/runner-group", s.GetInstallRunnerGroup)
		s.installRoute(installs, permissions.TelemetrySettingsRead).GET("/telemetry", s.GetInstallTelemetrySettings)
		s.installRoute(installs, permissions.InstallCollectorManage).POST("/telemetry/collector", s.EnsureInstallTelemetryCollector)
		s.installRoute(installs, permissions.InstallConfigRead).GET("/telemetry/collector", s.GetInstallTelemetryCollector)
		s.installRoute(installs, permissions.InstallCollectorManage).DELETE("/telemetry/collector", s.DeleteInstallTelemetryCollector)

		// runner bootstrap token
		s.installRoute(installs, permissions.InstallRunnerBootstrap).POST("/runner-bootstrap-token", s.CreateRunnerBootstrapToken)

		// install stacks
		s.installRoute(installs, permissions.InstallConfigRead).GET("/stack", s.GetInstallStackByInstallID)
		s.installRoute(installs, permissions.InstallHistoryRead).GET("/stack-runs", s.GetInstallStackRuns)

		// available roles
		s.installRoute(installs, permissions.InstallConfigRead).GET("/available-roles", s.GetAvailableRoles)

		// app permissions config with provisioning status
		s.installRoute(installs, permissions.InstallConfigRead).GET("/app-permissions-config", s.GetInstallAppPermissionsConfig)

		// install roles
		roles := installs.Group("/roles")
		{
			s.installRoute(roles, permissions.InstallConfigRead).GET("", s.GetInstallRoles)
			s.installRoute(roles, permissions.InstallConfigRead).GET("/latest", s.GetLatestInstallRoles)
			s.installRoute(roles, permissions.InstallHistoryRead).GET("/usages", s.GetInstallRoleUsages)
			s.installRoute(roles, permissions.InstallConfigure).PATCH("/:role_id", s.UpdateInstallRole)
		}

		// install config
		configs := installs.Group("/configs")
		{
			s.installRoute(configs, permissions.InstallConfigure).POST("", s.CreateInstallConfig)
			s.installRoute(configs, permissions.InstallConfigure).PATCH("/:config_id", s.UpdateInstallConfig)
		}

		// install app config versions
		s.installRoute(installs, permissions.InstallConfigRead).GET("/app-config-versions", s.GetInstallAppConfigVersions)
		s.installRoute(installs, permissions.InstallConfigRead).GET("/app-config-versions/:version_id/diff", s.GetInstallAppConfigVersionDiff)
		s.installRoute(installs, permissions.InstallConfigRead).GET("/app-configs/:config_id/diff", s.GetInstallAppConfigTreeDiff)
		s.installRoute(installs, permissions.InstallHistoryRead).GET("/deployments", s.GetInstallDeployments)
		s.installRoute(installs, permissions.InstallHistoryRead).GET("/deployments/:workflow_id", s.GetInstallDeployment)
		s.installRoute(installs, permissions.InstallHistoryRead).GET("/deployments/:workflow_id/source-diff", s.GetInstallDeploymentSourceDiff)
		s.installRoute(installs, permissions.InstallHistoryRead).GET("/deployment-summaries", s.GetInstallDeploymentSummaries)
		s.installRoute(installs, permissions.InstallReadOp).GET("/overview", s.GetInstallOverview)
		s.installRoute(installs, permissions.InstallExecute).POST("/resolve-drift", s.ResolveInstallDrift)
		s.installRoute(installs, permissions.InstallReadOp).GET("/reconcile", s.GetInstallReconcile)
		s.installRoute(installs, permissions.InstallHistoryRead).GET("/reconcile/freezes", s.GetReleasedReconcileFreezes)
		s.installRoute(installs, permissions.InstallHistoryRead).GET("/reconcile/cycles", s.GetInstallReconcileHistory)
		s.installRoute(installs, permissions.InstallHistoryRead).GET("/reconcile/cycles/:cycle_id", s.GetInstallReconcileCycle)
		s.installRoute(installs, permissions.InstallHistoryRead).GET("/reconcile/resources/:resource_id/attempts", s.GetInstallReconcileResourceAttempts)
		s.installRoute(installs, permissions.InstallExecute).POST("/reconcile/cycles", s.StartInstallReconcile)
		s.installRoute(installs, permissions.InstallExecute).POST("/reconcile/cycles/:cycle_id/retry", s.RetryInstallReconcileCycle)
		s.installRoute(installs, permissions.InstallExecute).POST("/reconcile/cycles/:cycle_id/restart", s.RestartInstallReconcileCycle)
		s.installRoute(installs, permissions.InstallExecute).POST("/reconcile/cycles/:cycle_id/cancel", s.CancelInstallReconcileCycle)
		s.installRoute(installs, permissions.InstallExecute).POST("/reconcile/freezes", s.SetInstallReconcileFreeze)
		s.installRoute(installs, permissions.InstallExecute).PATCH("/reconcile", s.SetInstallReconcileMode)
		s.installRoute(installs, permissions.InstallHistoryRead).GET("/activity", s.GetInstallActivity)
		s.installRoute(installs, permissions.InstallConfigRead).GET("/updates", s.GetInstallUpdates)
		s.installRoute(installs, permissions.InstallConfigRead).GET("/config-versions", s.GetInstallConfigVersions)
		s.installRoute(installs, permissions.InstallConfigRead).GET("/config-versions/:version_id/diff", s.GetInstallConfigVersionDiff)
		s.installRoute(installs, permissions.InstallHistoryRead).GET("/config-syncs", s.GetInstallConfigSyncs)
		s.installRoute(installs, permissions.InstallConfigure).POST("/app-config-updates", s.CreateInstallAppConfigUpdate)

		// install audit logs
		s.installRoute(installs, permissions.InstallHistoryRead).GET("/audit_logs", s.GetInstallAuditLogs)

		// install cli config
		s.installRoute(installs, permissions.InstallConfigRead).GET("/generate-cli-install-config", s.GenerateCLIInstallConfig)
	}

	// stack lookup by stack_id
	require.NativeRoute(ge, require.Point(permissions.InstallConfigRead, s.installHistoryTarget)).GET("/v1/installs/stacks/:stack_id", s.GetInstallStackByStackID)

	// org-level workflow queries (must be registered before /:workflow_id group)
	workflowLists := require.NativeRoute(ge, require.Collection(permissions.WorkflowRead, s.workflowCollection))
	workflowLists.GET("/v1/workflows/pending-approvals", s.GetOrgPendingApprovals)
	workflowLists.GET("/v1/workflows", s.GetOrgWorkflows)
	require.NativeRoute(ge, require.Collection(permissions.InstallExecute, s.workflowCollection)).POST("/v1/workflows/cancel", s.CancelWorkflows)

	// workflows (standalone)
	workflows := ge.Group("/v1/workflows/:workflow_id")
	{
		s.workflowRoute(workflows, workflowInspect).GET("", s.GetWorkflow)
		s.workflowRoute(workflows, workflowContinue).PATCH("", s.UpdateWorkflow)
		s.workflowRoute(workflows, workflowCancel).POST("/cancel", s.CancelWorkflow)
		s.workflowRoute(workflows, workflowInspect).GET("/queue-position", s.GetWorkflowQueuePosition)

		stepGroups := s.workflowRoute(workflows, workflowInspect).Group("/step-groups")
		{
			stepGroups.GET("", s.GetWorkflowStepGroups)
			stepGroups.GET("/:step_group_id", s.GetWorkflowStepGroup)
		}

		steps := workflows.Group("/steps")
		{
			s.workflowRoute(steps, workflowInspect).GET("", s.GetWorkflowSteps)
			s.workflowRoute(steps, workflowInspect).GET("/:step_id", s.GetWorkflowStep)
			s.workflowRoute(steps, workflowInspect).GET("/:step_id/await", s.AwaitWorkflowStep)
			s.workflowRoute(steps, workflowContinue).POST("/:step_id/retry", s.RetryWorkflowStep)
			s.workflowRoute(steps, workflowContinue).POST("/:step_id/skip", s.SkipWorkflowStep)
			s.workflowRoute(steps, workflowCancel).POST("/:step_id/cancel", s.CancelWorkflowStep)

			approvals := steps.Group("/:step_id/approvals/:approval_id")
			{
				s.workflowRoute(approvals, workflowInspect).GET("", s.GetWorkflowStepApproval)
				s.workflowRoute(approvals, workflowContinue).POST("/response", s.CreateWorkflowStepApprovalResponse)
				s.workflowRoute(approvals, workflowInspect).GET("/contents", s.GetWorkflowStepApprovalContents)
			}
		}
	}

	// deprecated install-workflows
	installWorkflows := ge.Group("/v1/install-workflows/:install_workflow_id")
	s.GET(s.workflowRoute(installWorkflows, workflowInspect), "", s.GetInstallWorkflow, api.APIContextTypePublic, true)
	s.PATCH(s.workflowRoute(installWorkflows, workflowContinue), "", s.UpdateInstallWorkflow, api.APIContextTypePublic, true)
	s.GET(s.workflowRoute(installWorkflows, workflowInspect), "/steps", s.GetInstallWorkflowSteps, api.APIContextTypePublic, true)
	s.GET(s.workflowRoute(installWorkflows, workflowInspect), "/steps/:install_workflow_step_id", s.GetInstallWorkflowStep, api.APIContextTypePublic, true)
	s.POST(s.workflowRoute(installWorkflows, workflowCancel), "/cancel", s.CancelInstallWorkflow, api.APIContextTypePublic, true)
	s.GET(s.workflowRoute(installWorkflows, workflowInspect), "/steps/:install_workflow_step_id/approvals/:approval_id", s.GetInstallWorkflowStepApproval, api.APIContextTypePublic, true)

	return nil
}

func (s *service) RegisterInternalRoutes(api *gin.Engine) error {
	// installs
	installs := api.Group("/v1/installs")
	{
		installs.GET("", s.GetAllInstalls)
		installs.GET("/details", s.AdminListInstallsDetails)
		installs.POST("/admin-forget-account-installs", s.ForgetAccountInstalls)

		// install-specific admin routes
		install := installs.Group("/:install_id")
		{
			install.POST("/admin-restart", s.RestartInstall)
			install.POST("/admin-restart-queues", s.RestartInstallQueues)
			install.GET("/admin-get", s.AdminGetInstall)
			install.GET("/admin-get-runner-group", s.AdminGetInstallRunnerGroup)
			install.GET("/admin-get-runner", s.AdminGetInstallRunner)
			install.PATCH("/admin-update-runner", s.AdminUpdateInstallRunner)
			install.POST("/admin-reconcile-entities", s.AdminReconcileInstallEntities)
			install.POST("/admin-generate-state", s.AdminInstallGenerateInstallState)
			install.POST("/admin-cleanup-tokens", s.AdminCleanupInstallTokens)
			install.POST("/admin-registry-prune", s.AdminRegistryPrune)

			// NOTE(JM): the following endpoints should be removed after workflows/independent runners are rolled out
			install.POST("/admin-reprovision", s.ReprovisionInstall)
			install.POST("/admin-forget", s.AdminForgetInstall)
			install.POST("/admin-unforget", s.AdminUnforgetInstall)
			install.POST("/admin-update-sandbox", s.AdminUpdateSandbox)
		}
	}

	// orgs
	orgs := api.Group("/v1/orgs/:org_id")
	{
		orgs.POST("/admin-forget-installs", s.ForgetOrgInstalls)
		orgs.GET("/admin-get-installs", s.AdminGetOrgInstalls)
		orgs.GET("/admin-get-forgotten-installs", s.AdminGetForgottenInstalls)
	}

	// install stack version runs
	installStackVersionRuns := api.Group("/v1/install-stack-version-runs")
	{
		installStackVersionRun := installStackVersionRuns.Group("/:install_stack_version_run_id")
		{
			installStackVersionRun.POST("/admin-trigger-stack-output-update", s.AdminTriggerInstallStackOutputUpdate)
		}
	}

	// temp for hackathon
	api.POST("/v1/admin-install-workflow-step-approve", s.AdminInstallWorkflowStepApprove)

	return nil
}

func (s *service) RegisterRunnerRoutes(engine *gin.Engine) error {
	s.POST(engine, "/v1/installs/:install_id/phone-home/:phone_home_id", s.InstallPhoneHomeRunner, api.APIContextTypeRunner, true)
	s.POST(engine, "/v1/installs/:install_id/phone-home/:phone_home_id/deprovision", s.InstallPhoneHomeDeprovision, api.APIContextTypeRunner, false)
	s.installRoute(engine, permissions.TelemetrySettingsRead).
		GET("/v1/installs/:install_id/telemetry/collector-settings", s.GetInstallTelemetryCollectorSettings)
	s.installRoute(engine, permissions.TelemetryTokenCreate).
		POST("/v1/installs/:install_id/telemetry/access-token", s.CreateInstallTelemetryAccessToken)
	return nil
}

func (s *service) RegisterAuthRoutes(api *gin.Engine) error {
	return nil
}

func (s *service) RegisterAdminDashboardRoutes(api *gin.Engine) error {
	return nil
}

func New(params Params) (*service, error) {
	issuer, err := telemetrytoken.New(params.Cfg)
	if err != nil {
		return nil, fmt.Errorf("initialize telemetry token issuer: %w", err)
	}
	cloudConnectionIssuer, _, err := cloudconnections.IssuerFromConfig(params.Cfg)
	if err != nil {
		return nil, err
	}

	return &service{
		RouteRegister: api.RouteRegister{
			EndpointAudit: params.EndpointAudit,
		},
		cfg:                  params.Cfg,
		l:                    params.L,
		v:                    params.V,
		db:                   params.DB,
		chDB:                 params.CHDB,
		mw:                   params.MW,
		componentHelpers:     params.ComponentHelpers,
		helpers:              params.Helpers,
		syncStatus:           syncstatus.New(params.DB, params.Helpers, params.BlobService, params.L).WithCanceller(params.FlowsClient),
		accountsHelpers:      params.AccountsHelpers,
		acctClient:           params.AcctClient,
		queueClient:          params.QueueClient,
		appsHelpers:          params.AppsHelpers,
		orgsHelpers:          params.OrgsHelpers,
		runnersHelpers:       params.RunnersHelpers,
		actionsHelpers:       params.ActionsHelpers,
		featuresClient:       params.FeaturesClient,
		flowsClient:          params.FlowsClient,
		blobSvc:              params.BlobService,
		audit:                params.Audit,
		workloadJWT:          workloadjwt.NewVerifier(),
		telemetryTokenIssuer: issuer,

		cloudConnectionIssuer: cloudConnectionIssuer,

		marketplaceSeller: params.Helpers.MarketplaceSeller,
	}, nil
}

func (s *service) RegisterSlackRoutes(api *gin.Engine) error {
	return nil
}

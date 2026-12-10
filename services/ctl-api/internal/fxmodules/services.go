package fxmodules

import (
	"go.uber.org/fx"

	accountsservice "github.com/nuonco/nuon/services/ctl-api/internal/app/accounts/service"
	actionsservice "github.com/nuonco/nuon/services/ctl-api/internal/app/actions/service"
	admindashboardservice "github.com/nuonco/nuon/services/ctl-api/internal/app/admin-dashboard/service"
	appbundlesservice "github.com/nuonco/nuon/services/ctl-api/internal/app/appbundles/service"
	appsservice "github.com/nuonco/nuon/services/ctl-api/internal/app/apps/service"
	authservice "github.com/nuonco/nuon/services/ctl-api/internal/app/auth/service"
	cloudconnectionsservice "github.com/nuonco/nuon/services/ctl-api/internal/app/cloud-connections/service"
	componentsservice "github.com/nuonco/nuon/services/ctl-api/internal/app/components/service"
	controlplanejobsservice "github.com/nuonco/nuon/services/ctl-api/internal/app/controlplanejobs/service"
	generalservice "github.com/nuonco/nuon/services/ctl-api/internal/app/general/service"
	identityprovidersservice "github.com/nuonco/nuon/services/ctl-api/internal/app/identity-providers/service"
	installsservice "github.com/nuonco/nuon/services/ctl-api/internal/app/installs/service"
	notebooksservice "github.com/nuonco/nuon/services/ctl-api/internal/app/notebooks/service"
	nuonctlmcpservice "github.com/nuonco/nuon/services/ctl-api/internal/app/nuonctl-mcp/service"
	oidcfederationservice "github.com/nuonco/nuon/services/ctl-api/internal/app/oidc-federation/service"
	oidcservice "github.com/nuonco/nuon/services/ctl-api/internal/app/oidc/service"
	onboardingservice "github.com/nuonco/nuon/services/ctl-api/internal/app/onboarding/service"
	orgsservice "github.com/nuonco/nuon/services/ctl-api/internal/app/orgs/service"
	policyreportsservice "github.com/nuonco/nuon/services/ctl-api/internal/app/policy_reports/service"
	queuesservice "github.com/nuonco/nuon/services/ctl-api/internal/app/queues/service"
	runbooksservice "github.com/nuonco/nuon/services/ctl-api/internal/app/runbooks/service"
	runnerauthservice "github.com/nuonco/nuon/services/ctl-api/internal/app/runner-auth/service"
	runnersservice "github.com/nuonco/nuon/services/ctl-api/internal/app/runners/service"
	slackservice "github.com/nuonco/nuon/services/ctl-api/internal/app/slack/service"
	stacksservice "github.com/nuonco/nuon/services/ctl-api/internal/app/stacks/service"
	tokensservice "github.com/nuonco/nuon/services/ctl-api/internal/app/tokens/service"
	triggersservice "github.com/nuonco/nuon/services/ctl-api/internal/app/triggers/service"
	vcsservice "github.com/nuonco/nuon/services/ctl-api/internal/app/vcs/service"
	"github.com/nuonco/nuon/services/ctl-api/internal/health"
	"github.com/nuonco/nuon/services/ctl-api/internal/httpbin"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/api"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/psql"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/docs"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/heartbeater"
)

// sharedServices are services needed by public, runner, and internal APIs.
// These do NOT include authservice which has strict config requirements.
var sharedServices = fx.Options(
	// Shared library providers needed by domain services.
	SlackLibsModule,
	// Infrastructure services (no swagger routes).
	fx.Provide(api.AsService(docs.New)),
	fx.Provide(api.AsService(health.New)),
	fx.Provide(api.AsService(httpbin.New)),
	fx.Provide(api.AsService(admindashboardservice.New)),
	// Domain services with swagger-annotated routes.
	fx.Provide(api.AsService(accountsservice.New)),
	fx.Provide(api.AsService(actionsservice.New)),
	fx.Provide(api.AsService(cloudconnectionsservice.New)),
	fx.Provide(api.AsService(appsservice.New)),
	fx.Provide(api.AsService(appbundlesservice.New)),
	fx.Provide(api.AsService(componentsservice.New)),
	fx.Provide(api.AsService(controlplanejobsservice.New)),
	fx.Provide(api.AsService(triggersservice.New)),
	fx.Provide(api.AsService(generalservice.New)),
	fx.Provide(api.AsService(identityprovidersservice.New)),
	fx.Provide(api.AsService(installsservice.New)),
	fx.Provide(api.AsService(notebooksservice.New)),
	fx.Provide(api.AsService(oidcfederationservice.New)),
	fx.Provide(api.AsService(oidcservice.New)),
	fx.Provide(api.AsService(orgsservice.New)),
	fx.Provide(api.AsService(policyreportsservice.New)),
	fx.Provide(api.AsService(queuesservice.New)),
	// fx.Provide(api.AsService(releasesservice.New)), // removed - releases being deprecated
	fx.Provide(api.AsService(runbooksservice.New)),
	fx.Provide(api.AsService(runnerauthservice.New)),
	fx.Provide(heartbeater.New),
	fx.Provide(runnersservice.NewRunnerHeartbeatCache),
	fx.Provide(runnersservice.NewRunnerJobWakeRegistry),
	fx.Invoke(runnersservice.StartRunnerJobNotifyListener),
	fx.Provide(api.AsService(runnersservice.New)),
	fx.Provide(api.AsService(slackservice.New)),
	fx.Provide(api.AsService(stacksservice.New)),
	fx.Provide(api.AsService(tokensservice.New)),
	fx.Provide(api.AsService(vcsservice.New)),
	fx.Provide(api.AsService(onboardingservice.New)),
	fx.Provide(onboardingservice.NewCatalog),
)

// PublicServicesModule provides services for the public API (excludes authservice).
var PublicServicesModule = fx.Module("public-services", sharedServices)

// RunnerServicesModule provides services for the runner API (excludes authservice).
var RunnerServicesModule = fx.Module("runner-services", sharedServices)

// InternalServicesModule provides services for the internal API (excludes authservice).
var InternalServicesModule = fx.Module("internal-services", sharedServices)

// AuthServicesModule provides services for the auth API (includes authservice).
var AuthServicesModule = fx.Module("auth-services",
	sharedServices,
	fx.Provide(api.AsService(authservice.New)),
)

// AdminDashboardServicesModule provides services for the admin dashboard API.
var AdminDashboardServicesModule = fx.Module("admin-dashboard-services",
	sharedServices,
	fx.Provide(psql.AsPSQLReplica(psql.NewReplica)),
)

// SlackServicesModule provides services for the dedicated Slack API.
var SlackServicesModule = fx.Module("slack-services", sharedServices)

// MCPServicesModule provides services for the MCP server (excludes authservice).
// The MCP server validates bearer tokens itself and no service registers MCP
// tools through authservice, so pulling it in would only impose authservice's
// config requirements (NUON_AUTH_CLIENT_SECRET et al) on the mcp deployment.
var MCPServicesModule = fx.Module("mcp-services", sharedServices)

var NuonctlMCPServicesModule = fx.Module("nuonctl-mcp-services",
	fx.Provide(api.AsNuonctlMCPService(nuonctlmcpservice.New)),
)

// AllServicesModule provides all services including authservice (for dev mode).
var AllServicesModule = fx.Module("all-services",
	sharedServices,
	fx.Provide(api.AsService(authservice.New)),
)

// ServicesModule is deprecated, use API-specific modules instead.
// Kept for backwards compatibility.
var ServicesModule = AllServicesModule

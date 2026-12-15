package nuon

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/go-openapi/runtime"
	httptransport "github.com/go-openapi/runtime/client"
	"github.com/go-playground/validator/v10"

	genclient "github.com/nuonco/nuon/sdks/nuon-go/client"
	"github.com/nuonco/nuon/sdks/nuon-go/client/operations"
	"github.com/nuonco/nuon/sdks/nuon-go/models"
)

//go:generate ./generate.sh
type Client interface {
	SetOrgID(orgID string)

	//  get / create org
	GetOrgs(ctx context.Context, query *models.GetPaginatedQuery) ([]*models.AppOrg, bool, error)
	CreateOrg(ctx context.Context, req *models.ServiceCreateOrgRequest) (*models.AppOrg, error)

	//  current org
	GetOrg(ctx context.Context) (*models.AppOrg, error)
	UpdateOrg(ctx context.Context, req *models.ServiceUpdateOrgRequest) (*models.AppOrg, error)
	DeleteOrg(ctx context.Context) (bool, error)

	// org invites and users
	CreateOrgInvite(ctx context.Context, req *models.ServiceCreateOrgInviteRequest) (*models.AppOrgInvite, error)
	CreateScopedOrgInvite(ctx context.Context, req *models.ServiceCreateScopedOrgInviteRequest) (*models.AppOrgInvite, error)
	UpdateOrgAccountRole(ctx context.Context, accountID string, req *models.ServiceUpdateOrgAccountRoleRequest) (*models.AppAccount, error)
	GetOrgInvites(ctx context.Context, query *models.GetPaginatedQuery) ([]*models.AppOrgInvite, bool, error)
	GetOrgMembers(ctx context.Context, query *models.GetPaginatedQuery) ([]*models.AppOrgMember, bool, error)

	// org webhooks
	GetCurrentOrgWebhooks(ctx context.Context) ([]*models.ServiceCurrentOrgWebhookResponse, error)
	CreateCurrentOrgWebhook(ctx context.Context, req *models.ServiceCreateCurrentOrgWebhookRequest) (*models.ServiceCurrentOrgWebhookResponse, error)
	UpdateCurrentOrgWebhook(ctx context.Context, webhookID string, req *models.ServiceUpdateCurrentOrgWebhookRequest) (*models.ServiceCurrentOrgWebhookResponse, error)
	DeleteCurrentOrgWebhook(ctx context.Context, webhookID string) error

	// slack channel subscriptions
	ListSlackOrgLinks(ctx context.Context) ([]*models.AppSlackOrgLink, error)
	ListSlackChannelSubscriptions(ctx context.Context) ([]*models.AppSlackChannelSubscription, error)
	CreateSlackChannelSubscription(ctx context.Context, req *models.ServiceCreateChannelSubscriptionRequest) (*models.AppSlackChannelSubscription, error)
	UpdateSlackChannelSubscription(ctx context.Context, subID string, req *models.ServiceUpdateChannelSubscriptionRequest) (*models.AppSlackChannelSubscription, error)
	DeleteSlackChannelSubscription(ctx context.Context, subID string) error

	// api tokens
	CreateToken(ctx context.Context, req *models.ServiceCreateTokenRequest) (*models.GithubComNuoncoNuonServicesCtlAPIInternalAppTokensServiceCreateTokenResponse, error)
	ListTokens(ctx context.Context, accountID, q string, query *models.GetPaginatedQuery) ([]*models.ServiceTokenResponse, bool, error)
	DeleteToken(ctx context.Context, tokenID string) error

	// static api tokens
	// Deprecated: use CreateToken with a service account instead.
	CreateStaticToken(ctx context.Context, req *models.ServiceCreateStaticTokenRequest) (*models.GithubComNuoncoNuonServicesCtlAPIInternalAppAccountsServiceStaticTokenResponse, error)
	// Deprecated: use ListTokens instead.
	ListStaticTokens(ctx context.Context) ([]*models.AppToken, error)
	// Deprecated: use DeleteToken instead.
	DeleteStaticToken(ctx context.Context, tokenID string) error

	// cloud connections
	CreateCloudConnection(ctx context.Context, req *models.ServiceCreateRequest) (*models.ServiceConnectionResponse, error)
	ListCloudConnections(ctx context.Context, query *models.GetPaginatedQuery) ([]*models.ServiceConnectionListResponse, bool, error)
	GetCloudConnection(ctx context.Context, connectionID string) (*models.ServiceConnectionResponse, error)
	VerifyCloudConnection(ctx context.Context, connectionID string) (*models.ServiceConnectionResponse, error)
	DeleteCloudConnection(ctx context.Context, connectionID string) error
	GetCloudConnectionSetup(ctx context.Context, connectionID string, repositories []string) (*models.ServiceSetupResponse, error)

	CreateImageRepository(ctx context.Context, req *models.ServiceCreateImageRepositoryRequest) (*models.AppImageRepository, error)
	ListImageRepositories(ctx context.Context, query *ListImageRepositoriesQuery) ([]*models.AppImageRepository, bool, error)
	GetImageRepository(ctx context.Context, repositoryID string) (*models.AppImageRepository, error)
	DeleteImageRepository(ctx context.Context, repositoryID string) error

	// roles and service accounts
	ListRoles(ctx context.Context) ([]*models.AppRole, error)
	ListRoleDefinitions(ctx context.Context) ([]*models.AppRoleDefinition, error)
	ListRoleDefinitionViews(ctx context.Context) ([]*models.AuthzRoleDefinitionView, error)
	GetAccountAccess(ctx context.Context, accountID string) (*models.AccountAccountAccess, string, error)
	SetAccountAccess(ctx context.Context, accountID, ifMatch string, req *models.AccountSetAccountAccessRequest) (*models.AccountAccountAccess, string, error)
	ListAccountBindings(ctx context.Context, accountID string) ([]*models.AppRoleBinding, error)
	GrantAccountBinding(ctx context.Context, accountID string, req *models.AccountBindingAssignment) (*models.AppRoleBinding, error)
	ReplaceAccountBinding(ctx context.Context, accountID, bindingID string, req *models.AccountBindingAssignment) (*models.AppRoleBinding, error)
	RevokeAccountBinding(ctx context.Context, accountID, bindingID string) error
	ListServiceAccounts(ctx context.Context, includeRunners, includeStacks bool, query *models.GetPaginatedQuery) ([]*models.ServiceServiceAccount, bool, error)
	GetServiceAccount(ctx context.Context, accountID string) (*models.ServiceServiceAccount, error)
	CreateServiceAccount(ctx context.Context, req *models.ServiceCreateServiceAccountRequest) (*models.AppAccount, error)
	UpdateServiceAccount(ctx context.Context, accountID string, req *models.ServiceUpdateServiceAccountRequest) (*models.AppAccount, error)
	UpdateServiceAccountRole(ctx context.Context, accountID string, req *models.ServiceUpdateServiceAccountRoleRequest) (*models.AppAccount, error)
	DeleteServiceAccount(ctx context.Context, accountID string) error
	// Deprecated: use CreateToken instead.
	CreateServiceAccountToken(ctx context.Context, accountID string, req *models.ServiceCreateServiceAccountTokenRequest) (*models.ServiceCreateServiceAccountTokenResponse, error)

	// app methods
	GetApp(ctx context.Context, appID string) (*models.AppApp, error)
	GetApps(ctx context.Context, query *models.GetPaginatedQuery) ([]*models.AppApp, bool, error)
	CreateApp(ctx context.Context, req *models.ServiceCreateAppRequest) (*models.AppApp, error)
	UpdateApp(ctx context.Context, appID string, req *models.ServiceUpdateAppRequest) (*models.AppApp, error)
	DeleteApp(ctx context.Context, appID string) (bool, error)

	GetAppBundles(ctx context.Context, appID string, query *GetAppBundlesQuery) ([]*models.ServiceBundleResponse, bool, error)
	GetAppBundle(ctx context.Context, appID, bundleID string) (*models.ServiceBundleResponse, error)
	CreateAppBundle(ctx context.Context, appID string, req *models.ServiceCreateBundleRequest) (*models.ServiceBundleResponse, error)
	CreateAppBundleDownloadGrant(ctx context.Context, appID, bundleID string) (*models.ServiceDownloadGrantResponse, error)

	GetAppConfigAWSMarketplacePackage(ctx context.Context, appID, configID, bucket, region, keyPrefix, agreementCheckURL string, w io.Writer) error
	StageAppConfigAWSMarketplacePackage(ctx context.Context, appID, configID string, req *models.ServiceStageAWSMarketplacePackageRequest) (*models.ServiceAWSMarketplaceStagedPackage, error)
	CreateAppAWSMarketplaceContainerVersion(ctx context.Context, appID string, req *models.ServiceCreateAWSMarketplaceContainerVersionRequest) (*models.AwsmarketplaceChangeSet, error)
	GetAppAWSMarketplaceRunnerImage(ctx context.Context, appID string) (*models.ServiceAWSMarketplaceRunnerImageTarget, error)
	CreateAppAWSMarketplaceRunnerImage(ctx context.Context, appID string, req *models.ServiceCreateAWSMarketplaceRunnerImageRequest) (*models.ServiceAWSMarketplaceRunnerImageRecorded, error)
	GetAppAWSMarketplaceChangeSet(ctx context.Context, appID, changeSetID string) (*models.AwsmarketplaceChangeSet, error)
	GetAppAWSMarketplaceChangeSets(ctx context.Context, appID string, query *models.GetPaginatedQuery) ([]*models.AppAppAWSMarketplaceChangeSet, bool, error)
	GetAppAWSMarketplaceListing(ctx context.Context, appID string) (*models.ServiceAWSMarketplaceListing, error)
	CreateAppAWSMarketplaceListing(ctx context.Context, appID string) (*models.AppAppAWSMarketplaceListing, error)
	PublishAppAWSMarketplaceListing(ctx context.Context, appID string) (*models.AppAppAWSMarketplaceListing, error)
	GetAppAWSMarketplaceTemplateRevisions(ctx context.Context, appID string) ([]*models.AppAppAWSMarketplaceTemplateRevision, error)
	RetireAppAWSMarketplaceTemplateRevision(ctx context.Context, appID, revisionID string) (*models.AppAppAWSMarketplaceTemplateRevision, error)
	GetInstallAWSMarketplaceTemplate(ctx context.Context, installID string) (*models.ServiceAWSMarketplaceInstallTemplate, error)
	EnrollAWSMarketplaceSubscription(ctx context.Context, appID string, req *models.ServiceEnrollAWSMarketplaceSubscriptionRequest) (*models.ServiceAWSMarketplaceEnrollment, error)

	// app branch methods
	GetOrgBranches(ctx context.Context) ([]*models.AppAppBranch, error)
	GetAppBranches(ctx context.Context, appID string, query *models.GetPaginatedQuery) ([]*models.AppAppBranch, bool, error)
	GetAppBranch(ctx context.Context, appID, appBranchID string) (*models.AppAppBranch, error)
	GetAppBranchAppConfigs(ctx context.Context, appID, appBranchID string, query *models.GetPaginatedQuery) ([]*models.AppAppConfig, bool, error)
	CreateAppBranch(ctx context.Context, appID string, req *models.ServiceCreateAppBranchRequest) (*models.AppAppBranch, error)
	UpdateAppBranch(ctx context.Context, appID, appBranchID string, req *models.ServiceUpdateAppBranchRequest) (*models.AppAppBranch, error)
	DeleteAppBranch(ctx context.Context, appID, appBranchID string) error
	CreateAppBranchConfig(ctx context.Context, appID, appBranchID string, req *models.ServiceCreateAppBranchConfigRequest) (*models.AppAppBranchConfig, error)
	GetAppBranchLatestConfig(ctx context.Context, appID, appBranchID string) (*models.AppAppBranchConfig, error)
	GetAppBranchPreviewSources(ctx context.Context, appID, appBranchID string) (*models.HelpersListPreviewSourcesResult, error)
	GetAppBranchPreviewInstallCandidates(ctx context.Context, appID, appBranchID, configID string) (*models.ServicePreviewInstallCandidatesResponse, error)
	TriggerAppBranchRun(ctx context.Context, appID, appBranchID string, req *models.ServiceTriggerAppBranchRunRequest) (*models.AppAppBranchRun, error)
	GetAppBranchRuns(ctx context.Context, appID, appBranchID string) ([]*models.AppWorkflow, error)
	GetAppBranchRunsWithQuery(ctx context.Context, appID, appBranchID string, query *GetAppBranchRunsQuery) ([]*models.AppWorkflow, bool, error)
	GetAppBranchRunBuilds(ctx context.Context, appID, appBranchID, runID string) ([]*models.AppComponentBuild, error)
	GetAppBranchRunInstallGroups(ctx context.Context, appID, appBranchID, runID string) ([]*models.AppInstallAppConfigVersion, error)
	GetInstallGroupRuns(ctx context.Context, appID, appBranchID, runID string) ([]*models.AppInstallGroupRun, error)

	// app sandbox config methods
	CreateAppSandboxConfig(ctx context.Context, appID string, req *models.ServiceCreateAppSandboxConfigRequest) (*models.AppAppSandboxConfig, error)
	GetAppSandboxLatestConfig(ctx context.Context, appID string) (*models.AppAppSandboxConfig, error)
	GetAppSandboxConfigs(ctx context.Context, appID string, query *models.GetPaginatedQuery) ([]*models.AppAppSandboxConfig, bool, error)
	GetAppSandboxBuilds(ctx context.Context, appID string, query *models.GetPaginatedQuery) ([]*models.AppAppSandboxBuild, bool, error)

	// app runner config methods
	CreateAppRunnerConfig(ctx context.Context, appID string, req *models.ServiceCreateAppRunnerConfigRequest) (*models.AppAppRunnerConfig, error)
	GetAppRunnerLatestConfig(ctx context.Context, appID string) (*models.AppAppRunnerConfig, error)
	GetAppRunnerConfigs(ctx context.Context, appID string, query *models.GetPaginatedQuery) ([]*models.AppAppRunnerConfig, bool, error)

	// app config methods
	GetAppConfigTemplate(ctx context.Context, appID string, typ models.ServiceAppConfigTemplateType) (*models.ServiceAppConfigTemplate, error)
	CreateAppConfig(ctx context.Context, appID string, req *models.ServiceCreateAppConfigRequest) (*models.AppAppConfig, error)
	SyncAppConfig(ctx context.Context, appID, appConfigID string) (*models.AppAppConfig, error)
	UpdateAppConfigInstalls(ctx context.Context, appID, appConfigID string, req *models.ServiceUpdateAppConfigInstallsRequest) error
	GetAppConfig(ctx context.Context, appID, appConfigID string, recurse *bool) (*models.AppAppConfig, error)
	GetAppLatestConfig(ctx context.Context, appID string) (*models.AppAppConfig, error)
	GetAppAllowedHosts(ctx context.Context, appID string) (*models.ServiceAppAllowedHosts, error)
	GetAppConfigs(ctx context.Context, appID string, query *models.GetPaginatedQuery) ([]*models.AppAppConfig, bool, error)
	UpdateAppConfig(ctx context.Context, appID, appConfigID string, req *models.ServiceUpdateAppConfigRequest) (*models.AppAppConfig, error)
	BuildAppConfig(ctx context.Context, appID, configID string, requestID ...string) (*models.AppWorkflow, error)

	// app installs config methods
	CreateAppInstallsConfig(ctx context.Context, appID string, req *models.ServiceCreateAppInstallsConfigRequest) (*models.AppAppInstallsConfig, error)

	ListTriggerEvents(ctx context.Context, limit int, trigger string) ([]*models.TriggerEventSummary, error)
	ListTriggerEventsPage(ctx context.Context, limit int, trigger, cursor string) (*models.TriggerEventPage, error)
	SearchTriggerEvents(ctx context.Context, filters models.TriggerEventListQuery) (*models.TriggerEventPage, error)
	GetTriggerEvent(ctx context.Context, id string) (*models.TriggerEvent, error)
	GetTriggerEventRaw(ctx context.Context, id string) (*models.TriggerEventRaw, error)
	ReplayTriggerEvent(ctx context.Context, id string) (*models.TriggerEventReplayResponse, error)
	ListTriggerEventDispatches(ctx context.Context, limit int) ([]*models.TriggerEventDispatch, error)
	ListTriggerEventDispatchesPage(ctx context.Context, limit int, eventID, cursor string) (*models.TriggerEventDispatchPage, error)
	GetTriggerEventDispatch(ctx context.Context, id string) (*models.TriggerEventDispatch, error)
	RetryTriggerEventDispatch(ctx context.Context, id string) (*models.TriggerEventDispatchRetryResponse, error)
	CreateTrigger(ctx context.Context, req *models.TriggerCreateRequest) (*models.TriggerCredentialResponse, error)
	ListTriggers(ctx context.Context) ([]*models.Trigger, error)
	GetTrigger(ctx context.Context, id string) (*models.Trigger, error)
	RotateTriggerSecret(ctx context.Context, id string) (*models.TriggerCredentialResponse, error)
	EnableTrigger(ctx context.Context, id string) (*models.Trigger, error)
	DisableTrigger(ctx context.Context, id string) (*models.Trigger, error)
	RevokeTriggerSecret(ctx context.Context, triggerID, secretID string) (*models.TriggerRevokeResponse, error)
	RevealTriggerSecret(ctx context.Context, triggerID, secretID string) (*models.TriggerSecretRevealResponse, error)
	GetTriggerIngressURL(ctx context.Context, id string) (*models.TriggerIngressURLResponse, error)
	RotateTriggerIngressURL(ctx context.Context, id string) (*models.TriggerCredentialResponse, error)
	DeleteTrigger(ctx context.Context, id string, force bool) error

	// app input config methods
	CreateAppInputConfig(ctx context.Context, appID string, req *models.ServiceCreateAppInputConfigRequest) (*models.AppAppInputConfig, error)
	GetAppInputLatestConfig(ctx context.Context, appID string) (*models.AppAppInputConfig, error)
	GetAppInstallInputConfig(ctx context.Context, appID, appBranchID string) (*models.AppAppInputConfig, error)
	GetAppInputConfig(ctx context.Context, appID, appInputConfigID string) (*models.AppAppInputConfig, error)
	GetAppInputConfigs(ctx context.Context, appID string, query *models.GetPaginatedQuery) ([]*models.AppAppInputConfig, bool, error)

	// app secrets config methods
	CreateAppSecretsConfig(ctx context.Context, appID string, req *models.ServiceCreateAppSecretsConfigRequest) (*models.AppAppSecretsConfig, error)
	GetLatestAppSecretsConfig(ctx context.Context, appID string) (*models.AppAppSecretsConfig, error)
	GetAppSecretsConfig(ctx context.Context, appID, appSecretConfigID string) (*models.AppAppSecretsConfig, error)

	// app kubernetes contexts config methods
	CreateAppKubernetesContextsConfig(ctx context.Context, appID string, req *models.ServiceCreateAppKubernetesContextsConfigRequest) (*models.AppAppKubernetesContextsConfig, error)

	// app permissions config methods
	CreateAppPermissionsConfig(ctx context.Context, appID string, req *models.ServiceCreateAppPermissionsConfigRequest) (*models.AppAppPermissionsConfig, error)
	GetLatestAppPermissionsConfig(ctx context.Context, appID string) (*models.AppAppPermissionsConfig, error)
	GetAppPermissionsConfig(ctx context.Context, appID, appSecretConfigID string) (*models.AppAppPermissionsConfig, error)

	// app operation roles
	CreateAppOperationRoleConfig(ctx context.Context, appID string, req *models.ServiceCreateAppOperationRoleConfigRequest) (*models.AppAppOperationRoleConfig, error)

	// app cloudformation stack config methods
	CreateAppStackConfig(ctx context.Context, appID string, req *models.ServiceCreateAppStackConfigRequest) (*models.AppAppStackConfig, error)
	GetAppStackConfig(ctx context.Context, appID, appStackConfigID string) (*models.AppAppStackConfig, error)

	// app permissions config methods
	CreateAppBreakGlassConfig(ctx context.Context, appID string, req *models.ServiceCreateAppBreakGlassConfigRequest) (*models.AppAppBreakGlassConfig, error)
	GetLatestAppBreakGlassConfig(ctx context.Context, appID string) (*models.AppAppBreakGlassConfig, error)
	GetAppBreakGlassConfig(ctx context.Context, appID, appSecretConfigID string) (*models.AppAppBreakGlassConfig, error)

	// app policies config methods
	CreateAppPoliciesConfig(ctx context.Context, appID string, req *models.ServiceCreateAppPoliciesConfigRequest) (*models.AppAppPoliciesConfig, error)
	GetLatestAppPoliciesConfig(ctx context.Context, appID string) (*models.AppAppPoliciesConfig, error)
	GetAppPoliciesConfig(ctx context.Context, appID, appSecretConfigID string) (*models.AppAppPoliciesConfig, error)
	GetAppPoliciesConfigs(ctx context.Context, appID string, query *models.GetPaginatedQuery) ([]*models.AppAppPoliciesConfig, bool, error)

	// policy reports
	GetPolicyReports(ctx context.Context, query *PolicyReportsQuery) ([]*models.AppPolicyReport, error)
	GetPolicyReport(ctx context.Context, reportID string) (*models.AppPolicyReport, error)
	ExportPolicyReport(ctx context.Context, reportID, format string) ([]byte, string, error)

	// app secret methods
	CreateAppSecret(ctx context.Context, appID string, req *models.ServiceCreateAppSecretRequest) (*models.AppAppSecret, error)
	GetAppSecrets(ctx context.Context, appID string, query *models.GetPaginatedQuery) ([]*models.AppAppSecret, bool, error)
	DeleteAppSecret(ctx context.Context, appID, secretID string) (bool, error)

	// general methods
	GetAuthMe(ctx context.Context) (*models.ServiceAuthMeResponse, error)
	ValidateToken(ctx context.Context) error
	GetVersion(ctx context.Context) (*APIVersion, error)
	GetCLIConfig(ctx context.Context) (*models.ServiceCLIConfig, error)
	GetCurrentUser(ctx context.Context) (*models.AppAccount, error)
	GetCloudPlatformRegions(ctx context.Context, cloudPlatform string) ([]*models.AppCloudPlatformRegion, error)

	// oidc workload identity federation
	ExchangeOIDCToken(ctx context.Context, req *models.ServiceExchangeOIDCTokenRequest) (*models.ServiceExchangeOIDCTokenResponse, error)
	CreateOIDCTrustPolicy(ctx context.Context, req *models.ServiceCreateOIDCTrustPolicyRequest) (*models.AppOIDCTrustPolicy, error)
	ListOIDCTrustPolicies(ctx context.Context) ([]*models.AppOIDCTrustPolicy, error)
	GetOIDCTrustPolicy(ctx context.Context, policyID string) (*models.AppOIDCTrustPolicy, error)
	UpdateOIDCTrustPolicy(ctx context.Context, policyID string, req *models.ServiceUpdateOIDCTrustPolicyRequest) (*models.AppOIDCTrustPolicy, error)
	DeleteOIDCTrustPolicy(ctx context.Context, policyID string) error

	// vcs connections
	CreateVCSConnectionCallback(ctx context.Context, req *models.ServiceCreateConnectionCallbackRequest) (*models.AppVCSConnection, error)
	GetVCSConnections(ctx context.Context, query *models.GetPaginatedQuery) ([]*models.AppVCSConnection, bool, error)
	GetVCSConnection(ctx context.Context, connID string) (*models.AppVCSConnection, error)
	GetVCSConnectionRepos(ctx context.Context, connID string) (*models.ServiceVCSConnectionReposResponse, error)
	GetAppVCSConnections(ctx context.Context, appID string, query *models.GetPaginatedQuery) ([]*models.ServiceAppVCSConnection, bool, error)
	GetAppVCSConnectionRepos(ctx context.Context, appID, connID string) (*models.ServiceAppVCSConnectionReposResponse, error)
	DeleteVCSConnection(ctx context.Context, connID string) error

	// installs
	CreateInstall(ctx context.Context, appID string, req *models.ServiceCreateInstallRequest) (*models.AppInstall, error)
	GetAppInstalls(ctx context.Context, appID string, query *models.GetPaginatedQuery) ([]*models.AppInstall, bool, error)
	GetAllInstalls(ctx context.Context, query *models.GetPaginatedQuery) ([]*models.AppInstall, bool, error)

	GetInstall(ctx context.Context, installID string) (*models.AppInstall, error)
	GetInstallReconcile(ctx context.Context, installID string) (*models.ServiceInstallReconcile, error)
	GetInstallReconcileCycle(ctx context.Context, installID, cycleID string) (*models.ServiceInstallReconcileRun, error)
	GetInstallReconcileHistory(ctx context.Context, installID, resourceID, before string, failures bool) (*models.ServiceReconcileHistory, error)
	GetAvailableRoles(ctx context.Context, installID string) ([]*models.ServiceAvailableRole, error)
	UpdateInstall(ctx context.Context, installID string, req *models.ServiceUpdateInstallRequest) (*models.AppInstall, error)
	MoveInstallToAppBranch(ctx context.Context, installID, appBranchID, appBranchGroup string) (*models.AppInstall, error)
	DeleteInstall(ctx context.Context, installID string, requestID ...string) (*models.AppWorkflowResponse, error)
	ForgetInstall(ctx context.Context, installID string) (bool, error)
	ReprovisionInstall(ctx context.Context, installID string, role string, requestID ...string) (*models.AppWorkflowResponse, error)
	ReprovisionInstallStack(ctx context.Context, installID string, role string, requestID ...string) (*models.AppWorkflowResponse, error)
	DeprovisionInstall(ctx context.Context, installID string, role string, requestID ...string) (*models.AppWorkflowResponse, error)
	AddInstallLabels(ctx context.Context, installID string, labels map[string]string) (*models.AppInstall, error)
	RemoveInstallLabels(ctx context.Context, installID string, keys []string) (*models.AppInstall, error)

	// install config
	CreateInstallConfig(ctx context.Context, installID string, req *models.ServiceCreateInstallConfigRequest) (*models.AppInstallConfig, error)
	UpdateInstallConfig(ctx context.Context, installID, configID string, req *models.ServiceUpdateInstallConfigRequest) (*models.AppInstallConfig, error)

	// install cli config
	GenerateCLIInstallConfig(ctx context.Context, installID string) ([]byte, error)

	// install deploys
	GetInstallDeploys(ctx context.Context, installID string, query *models.GetPaginatedQuery) ([]*models.AppInstallDeploy, bool, error)
	CreateInstallDeploy(ctx context.Context, installID string, req *models.ServiceCreateInstallDeployRequest) (*models.AppInstallDeploy, error)
	GetInstallDeploy(ctx context.Context, installID, deployID string) (*models.AppInstallDeploy, error)
	GetInstallLatestDeploy(ctx context.Context, installID string) (*models.AppInstallDeploy, error)

	// install components
	GetInstallsHealth(ctx context.Context, appID, labels string) (*models.ServiceInstallsHealthResponse, error)
	GetInstallComponents(ctx context.Context, installID string, query *models.GetPaginatedQuery, opts ...GetInstallComponentsOpts) ([]*models.AppInstallComponent, bool, error)
	ToggleInstallComponent(ctx context.Context, installID, componentID string, req *models.ServiceToggleInstallComponentRequest) (*models.AppWorkflowResponse, error)
	TeardownInstallComponent(ctx context.Context, installID, componentID string, roleName string, requestID ...string) (*models.AppWorkflowResponse, error)
	RecoverInstallComponentHelmRelease(ctx context.Context, installID, componentID string, roleName string, requestID ...string) (*models.AppWorkflowResponse, error)
	ForgetInstallComponent(ctx context.Context, installID, componentID string) error
	TeardownInstallComponents(ctx context.Context, installID string, role string, requestID ...string) (*models.AppWorkflowResponse, error)
	DeployInstallComponents(ctx context.Context, installID string, roleName string, planOnly bool, requestID ...string) (*models.AppWorkflowResponse, error)
	GetInstallComponentDeploys(ctx context.Context, installID, componentID string, query *models.GetPaginatedQuery) ([]*models.AppInstallDeploy, bool, error)
	GetInstallComponentBuilds(ctx context.Context, installID, componentID string, query *models.GetPaginatedQuery) ([]*models.AppComponentBuild, bool, error)
	GetInstallComponent(ctx context.Context, installID, componentID string) (*models.AppInstallComponent, error)
	GetInstallComponentLatestDeploy(ctx context.Context, installID, componentID string) (*models.AppInstallDeploy, error)
	GetInstallComponentOutputs(ctx context.Context, installID, componentID string) (any, error)

	// install sandbox
	DeprovisionInstallSandbox(ctx context.Context, installID string, role string, requestID ...string) (*models.AppWorkflowResponse, error)
	ReprovisionInstallSandbox(ctx context.Context, installID string, skipComponents bool, role string, requestID ...string) (*models.AppWorkflowResponse, error)
	GetInstallSandboxRuns(ctx context.Context, installID string, query *models.GetPaginatedQuery) ([]*models.AppInstallSandboxRun, bool, error)
	GetInstallSandboxRun(ctx context.Context, installID, runID string) (*models.AppInstallSandboxRun, error)

	// install inputs
	GetInstallInputs(ctx context.Context, installID string, query *models.GetPaginatedQuery) ([]*models.AppInstallInputs, bool, error)
	GetInstallCurrentInputs(ctx context.Context, installID string) (*models.AppInstallInputs, error)
	CreateInstallInputs(ctx context.Context, installID string, req *models.ServiceCreateInstallInputsRequest) (*models.AppInstallInputs, error)
	UpdateInstallInputs(ctx context.Context, installID string, req *models.ServiceUpdateInstallInputsRequest) (*models.AppInstallInputs, error)
	GetInstallDeployments(ctx context.Context, installID string, query *GetInstallDeploymentsQuery) (*models.ServiceGetInstallDeploymentsResponse, error)
	GetInstallDeploymentSummaries(ctx context.Context, installID string, query *GetInstallDeploymentSummariesQuery) (*models.ServiceGetInstallDeploymentSummariesResponse, error)

	// workflows
	GetWorkflows(ctx context.Context, installID string, query *models.GetPaginatedQuery) ([]*models.AppWorkflow, bool, error)
	GetInstallWorkflows(ctx context.Context, installID string, query *GetInstallWorkflowsQuery) ([]*models.AppWorkflow, bool, error)
	GetWorkflow(ctx context.Context, workflowID string) (*models.AppWorkflow, error)
	GetWorkflowSteps(ctx context.Context, workflowID string) ([]*models.AppWorkflowStep, error)
	GetWorkflowStep(ctx context.Context, workflowID, stepID string) (*models.AppWorkflowStep, error)
	CancelWorkflow(ctx context.Context, workflowID string) (*operations.CancelWorkflowAccepted, error)
	UpdateWorkflow(ctx context.Context, workflowID string, req *models.ServiceUpdateWorkflowRequest) (*models.AppWorkflow, error)
	CreateWorkflowStepApprovalResponse(cxt context.Context, workflowID string, workflowStepID string, approvalID string, req *models.ServiceCreateWorkflowStepApprovalResponseRequest) (*models.ServiceCreateWorkflowStepApprovalResponseResponse, error)
	GetWorkflowStepApprovalContents(ctx context.Context, workflowID string, workflowStepID string, workflowApprovalID string) (interface{}, error)
	RetryWorkflowStep(ctx context.Context, workflowID, stepID string, req *models.ServiceRetryWorkflowStepRequest) error

	// org-level workflow queries
	GetOrgWorkflows(ctx context.Context, query *GetOrgWorkflowsQuery) ([]*models.AppWorkflow, error)
	GetOrgPendingApprovals(ctx context.Context) ([]*models.AppWorkflowStepApproval, error)

	// install runner
	GetInstallRunnerGroup(ctx context.Context, installID string) (*models.AppRunnerGroup, error)

	// runner management
	RunnerMngRestart(ctx context.Context, runnerID string) error
	RunnerMngShutDown(ctx context.Context, runnerID string) error
	RunnerMngVMShutDown(ctx context.Context, runnerID string) error

	// runner queries
	GetRunnerCardDetails(ctx context.Context, runnerID string) (*models.ServiceRunnerCardDetailsResponse, error)
	GetRunnerJobs(ctx context.Context, runnerID string, groups string, limit int64) ([]*models.AppRunnerJob, error)
	ListRunnerProcesses(ctx context.Context, runnerID string, status string, limit int64) ([]*models.AppRunnerProcess, error)
	GetLatestRunnerHeartBeats(ctx context.Context, runnerID string) (models.ServiceLatestRunnerHeartBeats, error)
	GetRunnerRecentHealthChecks(ctx context.Context, runnerID string, processID string) ([]*models.AppRunnerHealthCheck, error)

	// runner job plan
	// Deprecated: use GetRunnerJobCompositePlan.
	GetRunnerJobPlan(ctx context.Context, runnerJobID string) (string, error)
	GetRunnerJobCompositePlan(ctx context.Context, runnerJobID string) (*models.PlantypesCompositePlan, error)

	// install stacks
	GetInstallStack(ctx context.Context, installID string) (*models.AppInstallStack, error)
	GetInstallStackByID(ctx context.Context, stackID string) (*models.AppInstallStack, error)

	// log stream/logs
	GetLogStream(ctx context.Context, logStreamID string) (*models.AppLogStream, error)
	LogStreamReadLogs(ctx context.Context, logStreamId string, offset string, order string, filters *LogStreamLogFilters) ([]*models.AppOtelLogRecord, error)
	LogStreamReadLogsWithNextOffset(ctx context.Context, logStreamId string, offset string, order string, filters *LogStreamLogFilters) ([]*models.AppOtelLogRecord, string, error)
	LogStreamTailLogs(ctx context.Context, logStreamID string, since string, wait string, filters *LogStreamLogFilters) (*models.ServiceLogStreamTailLogsResponse, error)

	// terraform workspaces
	GetTerraformWorkspaceStatesJSON(ctx context.Context, workspaceID string) ([]*models.AppTerraformWorkspaceStateJSON, error)
	GetTerraformWorkspaceStates(ctx context.Context, workspaceID string) ([]*models.AppTerraformWorkspaceState, error)
	GetTerraformWorkspaceLatestState(ctx context.Context, workspaceID string) (*models.AppTerraformWorkspaceState, error)
	GetTerraformWorkspaceLatestStateJSON(ctx context.Context, workspaceID string) (json.RawMessage, error)

	// components
	GetAllComponents(ctx context.Context, query *models.GetPaginatedQuery) ([]*models.AppComponent, bool, error)
	GetAppComponents(ctx context.Context, appID string, query *models.GetPaginatedQuery) ([]*models.AppComponent, bool, error)
	GetAppComponent(ctx context.Context, appID, componentNameOrID string) (*models.AppComponent, error)
	CreateComponent(ctx context.Context, appID string, req *models.ServiceCreateComponentRequest) (*models.AppComponent, error)

	GetComponent(ctx context.Context, componentID string) (*models.AppComponent, error)
	UpdateComponent(ctx context.Context, componentID string, req *models.ServiceUpdateComponentRequest) (*models.AppComponent, error)
	DeleteComponent(ctx context.Context, componentID string) (bool, error)

	// component configs
	CreateTerraformModuleComponentConfig(ctx context.Context, componentID string, req *models.ServiceCreateTerraformModuleComponentConfigRequest) (*models.AppTerraformModuleComponentConfig, error)
	CreatePulumiComponentConfig(ctx context.Context, componentID string, req *models.ServiceCreatePulumiComponentConfigRequest) (*models.AppPulumiComponentConfig, error)
	CreateHelmComponentConfig(ctx context.Context, componentID string, req *models.ServiceCreateHelmComponentConfigRequest) (*models.AppHelmComponentConfig, error)
	CreateExternalImageComponentConfig(ctx context.Context, componentID string, req *models.ServiceCreateExternalImageComponentConfigRequest) (*models.AppExternalImageComponentConfig, error)
	CreateJobComponentConfig(ctx context.Context, componentID string, req *models.ServiceCreateJobComponentConfigRequest) (*models.AppJobComponentConfig, error)
	GetComponentConfigs(ctx context.Context, componentID string, query *models.GetPaginatedQuery) ([]*models.AppComponentConfigConnection, bool, error)
	GetComponentLatestConfig(ctx context.Context, componentID string) (*models.AppComponentConfigConnection, error)
	CreateKubernetesComponentConfig(ctx context.Context, componentID string, req *models.ServiceCreateKubernetesManifestComponentConfigRequest) (*models.AppKubernetesManifestComponentConfig, error)

	// builds
	CreateComponentBuild(ctx context.Context, componentID string, req *models.ServiceCreateComponentBuildRequest) (*models.AppComponentBuild, error)
	GetComponentBuilds(ctx context.Context, componentID, appID string, query *models.GetPaginatedQuery) ([]*models.AppComponentBuild, bool, error)
	GetComponentLatestBuild(ctx context.Context, componentID string) (*models.AppComponentBuild, error)
	GetComponentBuild(ctx context.Context, componentID, buildID string) (*models.AppComponentBuild, error)
	GetBuild(ctx context.Context, buildID string) (*models.AppComponentBuild, error)

	// actions
	GetActionWorkflows(ctx context.Context, appID string, query *models.GetPaginatedQuery) ([]*models.AppActionWorkflow, bool, error)
	GetActionWorkflow(ctx context.Context, actionWorkflowID string) (*models.AppActionWorkflow, error)
	GetAppActionWorkflow(ctx context.Context, appID, actionWorkflowID string) (*models.AppActionWorkflow, error)
	CreateActionWorkflow(ctx context.Context, appID string, req *models.ServiceCreateAppActionWorkflowRequest) (*models.AppActionWorkflow, error)
	UpdateActionWorkflow(ctx context.Context, actionWorkflowID string, req *models.ServiceUpdateActionWorkflowRequest) (*models.AppActionWorkflow, error)
	DeleteActionWorkflow(ctx context.Context, actionWorkflowID string) (bool, error)
	GetActionWorkflowConfigs(ctx context.Context, actionWorkflowID string) ([]*models.AppActionWorkflowConfig, error)
	GetActionWorkflowConfig(ctx context.Context, actionWorkflowConfigID string) (*models.AppActionWorkflowConfig, error)
	CreateActionWorkflowConfig(ctx context.Context, actionWorkflowID string, req *models.ServiceCreateActionWorkflowConfigRequest) (*models.AppActionWorkflowConfig, error)
	GetInstallActionWorkflows(ctx context.Context, installID string, query *models.GetPaginatedQuery) ([]*models.AppInstallActionWorkflow, bool, error)
	GetInstallActionWorkflowRecentRuns(ctx context.Context, installID, actionWorkflowID string, query *models.GetPaginatedQuery) (*models.AppInstallActionWorkflow, bool, error)
	CreateInstallActionWorkflowRun(ctx context.Context, installID string, req *models.ServiceCreateInstallActionWorkflowRunRequest) error
	CreateInstallActionWorkflowRunWithResponse(ctx context.Context, installID string, req *models.ServiceCreateInstallActionWorkflowRunRequest) (*models.AppWorkflowResponse, error)
	CreateAdHocAction(ctx context.Context, installID string, req *models.ServiceCreateAdHocActionRequest) (*models.ServiceCreateAdHocActionResponse, error)
	GetInstallActionWorkflowRun(ctx context.Context, installID, runID string) (*models.AppInstallActionWorkflowRun, error)
	GetInstallActionWorkflowOutputs(ctx context.Context, installID, actionID string) (any, error)
	GetActionWorkflowLatestConfig(ctx context.Context, actionWorkflowID string) (*models.AppActionWorkflowConfig, error)

	// runbooks - app level
	GetAppRunbook(ctx context.Context, appID, nameOrID string) (*models.AppRunbook, error)
	CreateRunbook(ctx context.Context, appID string, req *models.ServiceCreateRunbookRequest) (*models.AppRunbook, error)
	UpdateRunbook(ctx context.Context, runbookID string, req *models.ServiceUpdateRunbookRequest) (*models.AppRunbook, error)
	CreateRunbookConfig(ctx context.Context, runbookID string, req *models.ServiceCreateRunbookConfigRequest) (*models.AppRunbookConfig, error)

	// runbooks - install level
	GetInstallRunbooks(ctx context.Context, installID string) ([]*models.AppInstallRunbook, error)
	GetInstallRunbook(ctx context.Context, installID, runbookID string) (*models.AppInstallRunbook, error)
	CreateInstallRunbookRun(ctx context.Context, installID, runbookID string, requestID ...string) (*models.AppInstallRunbookRun, error)
	CreateInstallRunbookRunWithRequest(ctx context.Context, installID, runbookID string, req *models.ServiceCreateRunbookRunRequest) (*models.AppInstallRunbookRun, error)
	GetInstallRunbookRun(ctx context.Context, installID, runID string) (*models.AppInstallRunbookRun, error)
	GetInstallRunbookRuns(ctx context.Context, installID, runbookIDOrName string, query *models.GetPaginatedQuery) ([]*models.AppInstallRunbookRun, bool, error)
}

var _ Client = (*client)(nil)

type client struct {
	v *validator.Validate

	APIURL   string `validate:"required"`
	APIToken string
	OrgID    string

	httpTransport http.RoundTripper
	genClient     *genclient.Nuon
	appTransport  *appTransport
}

type clientOption func(*client) error

func New(opts ...clientOption) (*client, error) {
	c := &client{}
	for _, opt := range opts {
		if err := opt(c); err != nil {
			return nil, err
		}
	}

	if c.v == nil {
		c.v = validator.New()
	}

	c.APIURL = strings.TrimRight(c.APIURL, "/")

	if err := c.v.Struct(c); err != nil {
		return nil, err
	}

	apiURL, err := url.Parse(c.APIURL)
	if err != nil {
		return nil, fmt.Errorf("unable to parse api url: %w", err)
	}

	baseTransport := c.httpTransport
	if baseTransport == nil {
		baseTransport = http.DefaultTransport
	}

	transport := httptransport.New(apiURL.Host, apiURL.Path, []string{apiURL.Scheme})
	transport.Consumers["application/zip"] = runtime.ByteStreamConsumer()
	appTransport := &appTransport{
		authToken: c.APIToken,
		orgID:     c.OrgID,
		transport: baseTransport,
	}
	c.appTransport = appTransport
	transport.Transport = appTransport
	genClient := genclient.New(transport, nil)
	c.genClient = genClient

	return c, nil
}

// WithAuthToken specifies the auth token to use
func WithAuthToken(token string) clientOption {
	return func(c *client) error {
		c.APIToken = token
		return nil
	}
}

// WithURL specifies the url to use
func WithURL(url string) clientOption {
	return func(c *client) error {
		c.APIURL = url
		return nil
	}
}

// WithOrgID specifies the org id to use
func WithOrgID(orgID string) clientOption {
	return func(c *client) error {
		c.OrgID = orgID
		return nil
	}
}

// WithHTTPTransport specifies a base http transport to use for api requests
func WithHTTPTransport(transport http.RoundTripper) clientOption {
	return func(c *client) error {
		c.httpTransport = transport
		return nil
	}
}

// WithValidator specifies a validator to use
func WithValidator(v *validator.Validate) clientOption {
	return func(c *client) error {
		c.v = v
		return nil
	}
}

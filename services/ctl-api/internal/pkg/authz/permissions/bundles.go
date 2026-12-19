package permissions

const (
	OrgRead                BundleID = "org:read"
	OrgWrite               BundleID = "org:write"
	AppRead                BundleID = "app:read"
	InstallRead            BundleID = "install:read"
	InstallWrite           BundleID = "install:write"
	InstallEditor          BundleID = "install:editor"
	InstallAdmin           BundleID = "install:admin"
	OrgAccessRead          BundleID = "org_access:read"
	OrgReaderCompatibility BundleID = "org_reader:compatibility"
	RunnerProtocol         BundleID = "runner:protocol"
	RunnerInstallProtocol  BundleID = "runner_install:protocol"
	RunnerJobProtocol      BundleID = "runner_job:protocol"
	JobRunnerProtocol      BundleID = "job_runner:protocol"
	JobInstallProtocol     BundleID = "job_install:protocol"
	StackProtocol          BundleID = "stack:protocol"
	CollectorProtocol      BundleID = "collector:protocol"
	PhoneHomeProtocol      BundleID = "phone_home:protocol"
	LogWriterProtocol      BundleID = "log_writer:protocol"
	RunnerJobRead          BundleID = "runner_job:read"
	AppDefinitionRead      BundleID = "app_definition:read"
	AppDefinitionWrite     BundleID = "app_definition:write"
	AppEditor              BundleID = "app:editor"
	AppAdmin               BundleID = "app:admin"
	OrgEdit                BundleID = "org:edit"
	AppMarketplaceSignup   BundleID = "app:marketplace_signup"
)

func BundleDefinitions() []BundleDefinition {
	org := []ResourceKind{KindOrg}
	app := []ResourceKind{KindOrg, KindApp}
	install := []ResourceKind{KindOrg, KindApp, KindInstall}
	return []BundleDefinition{
		{ID: RunnerJobRead, Title: "Job Reader", Description: "Read jobs and their validated associated streams.", Scopes: []ResourceKind{KindOrg, KindApp, KindInstall, KindRunnerJob}, Members: []PermissionRef{RunnerJobReadOp.Ref(), LogStreamRead.Ref()}},
		{ID: InstallRead, Title: "Install Reader", Description: "Read installs and their owned state, configuration (including stack input values), Helm releases, runner health/configuration, telemetry settings, history, workflows, jobs and logs, plus basic org details and features.", Scopes: install, Members: []PermissionRef{OrgReadOp.Ref(), OrgFeaturesRead.Ref(), InstallReadOp.Ref(), InstallStateRead.Ref(), InstallConfigRead.Ref(), InstallHistoryRead.Ref(), InstallActionRead.Ref(), InstallRunbookRead.Ref(), NotebookRead.Ref(), WorkflowRead.Ref(), RunnerRead.Ref(), RunnerJobRead.Ref(), LogStreamRead.Ref(), PolicyReportRead.Ref(), QueueRead.Ref(), TerraformRead.Ref(), TelemetrySettingsRead.Ref(), StackConfigRead.Ref(), RunnerComponentHealthRead.Ref(), RunnerSandboxConfigRead.Ref(), HelmReleaseRead.Ref()}},
		{ID: InstallEditor, Title: "Install Editor", Description: "Read and configure installs, execute configured operations, control workflows and restart, update or shut down runners. Configured execution can deploy and tear down infrastructure.", Scopes: install, Members: []PermissionRef{InstallRead.Ref(), InstallConfigure.Ref(), InstallExecute.Ref(), RunnerControl.Ref()}},
		{ID: InstallAdmin, Title: "Install Admin", Description: "Edit installs and administer their control-plane records, including deletion and forgetting resources.", Scopes: install, Members: []PermissionRef{InstallEditor.Ref(), InstallAdminister.Ref()}},
		{ID: InstallWrite, Title: "Install write", Description: "Broad existing management authority, including administrative cleanup, arbitrary code, runner bootstrap, collector identities and state backends.", Scopes: install, Members: []PermissionRef{InstallConfigure.Ref(), InstallExecute.Ref(), InstallAdminister.Ref(), InstallRunnerBootstrap.Ref(), InstallCollectorManage.Ref(), ActionAdhocExecute.Ref(), NotebookCreate.Ref(), NotebookUpdate.Ref(), NotebookDelete.Ref(), NotebookExecute.Ref(), RunnerJobCancel.Ref(), RunnerControl.Ref(), RunnerSettingsUpdate.Ref(), RunnerTokenPrune.Ref(), TerraformCreate.Ref(), TerraformDelete.Ref(), TerraformLock.Ref(), TerraformStateWrite.Ref()}},
		{ID: AppRead, Title: "App Reader", Description: "Read apps and their supported owned installs, workflows, jobs and logs.", Scopes: app, Members: []PermissionRef{AppReadOp.Ref(), AppDefinitionRead.Ref(), AppBundleRead.Ref(), ActionRead.Ref(), RunbookRead.Ref(), InstallRead.Ref(), WorkflowRead.Ref(), RunnerJobRead.Ref(), LogStreamRead.Ref(), PolicyReportRead.Ref(), PolicyAnalyticsRead.Ref()}},
		{ID: OrgRead, Title: "Org Reader", Description: "Read the org and supported owned apps, installs, workflows, jobs and logs.", Scopes: org, Members: []PermissionRef{OrgReadOp.Ref(), MemberRead.Ref(), InviteRead.Ref(), OrgStatsRead.Ref(), OrgFeaturesRead.Ref(), WebhookRead.Ref(), RoleRead.Ref(), AppRead.Ref(), InstallRead.Ref(), WorkflowRead.Ref(), RunnerJobRead.Ref(), LogStreamRead.Ref(), QueueRead.Ref(), QueueGraphRead.Ref(), CloudConnectionRead.Ref(), ImageRepositoryRead.Ref(), VCSConnectionRead.Ref(), SlackConnectionRead.Ref(), TriggerRead.Ref(), ExecutionConfigRead.Ref(), StackConfigRead.Ref(), TelemetrySettingsRead.Ref(), RunnerComponentHealthRead.Ref(), RunnerSandboxConfigRead.Ref(), HelmReleaseRead.Ref()}},
		{ID: AppEditor, Title: "App Editor", Description: "Author app definitions, actions and runbooks; activate configuration and run branch automation; create installs and operate them with Install Editor authority, for current and future targets within the app. Cannot delete or forget install records, delete the app or manage access.", Scopes: app, Members: []PermissionRef{
			AppRead.Ref(), AppDefinitionWrite.Ref(), AppAutomationManage.Ref(), AppBundleCreate.Ref(), AppBundleDownload.Ref(),
			ActionCreate.Ref(), ActionUpdate.Ref(), ActionDelete.Ref(), ActionConfigWrite.Ref(),
			RunbookCreate.Ref(), RunbookUpdate.Ref(), RunbookDelete.Ref(), RunbookConfigWrite.Ref(),
			InstallCreate.Ref(), MarketplaceSignup.Ref(), InstallEditor.Ref(),
		}},
		{ID: AppAdmin, Title: "App Admin", Description: "App Editor plus deleting and forgetting the app's install and component records. Cannot delete the app or manage access.", Scopes: app, Members: []PermissionRef{AppEditor.Ref(), InstallAdminister.Ref()}},
		{ID: OrgEdit, Title: "Org Editor", Description: "Create and operate apps and installs across the organization, including org-owned runner control, Slack and webhook delivery, and the full trigger lifecycle including ingress credentials. Excludes app deletion, install record administration, direct break-glass operations, cloud/VCS/image-repository administration, Nuon credential administration, org settings and access management.", Scopes: org, Members: []PermissionRef{
			OrgRead.Ref(), AppCreate.Ref(), AppEditor.Ref(), OnboardingManage.Ref(),
			WebhookCreate.Ref(), WebhookUpdate.Ref(), WebhookDelete.Ref(), SlackConnectionStart.Ref(), SlackConnectionDelete.Ref(), SlackSubscriptionManage.Ref(),
			TriggerCreate.Ref(), TriggerDelete.Ref(), TriggerCredentialManage.Ref(), TriggerUpdate.Ref(), TriggerReplay.Ref(), TriggerRetry.Ref(),
		}},
		{ID: OrgWrite, Title: "Org write", Description: "Organization-wide writes, including deletion, automation, credential issuance and access administration. Not an Editor preset.", Scopes: org, Members: []PermissionRef{
			OrgUpdate.Ref(), OrgDelete.Ref(), OrgTelemetryUpdate.Ref(), MemberJoin.Ref(), MemberRemove.Ref(), MemberRoleUpdate.Ref(),
			InviteCreate.Ref(), InviteRevoke.Ref(), OrgFeaturesUpdate.Ref(), WebhookCreate.Ref(), WebhookUpdate.Ref(), WebhookDelete.Ref(),
			AppCreate.Ref(), AppDelete.Ref(), AppAutomationManage.Ref(), AppDefinitionWrite.Ref(), AppBundleCreate.Ref(), AppBundleDownload.Ref(),
			InstallCreate.Ref(), MarketplaceSignup.Ref(), InstallWrite.Ref(), ActionCreate.Ref(), ActionUpdate.Ref(), ActionDelete.Ref(), ActionConfigWrite.Ref(), ActionRunLogsDelete.Ref(),
			RunbookCreate.Ref(), RunbookUpdate.Ref(), RunbookDelete.Ref(), RunbookConfigWrite.Ref(), OnboardingManage.Ref(),
			CloudConnectionCreate.Ref(), CloudConnectionDelete.Ref(), CloudConnectionVerify.Ref(), ImageRepositoryCreate.Ref(), ImageRepositoryDelete.Ref(),
			VCSConnectionCreate.Ref(), VCSConnectionDelete.Ref(), VCSWebhookSubscribe.Ref(), SlackConnectionStart.Ref(), SlackConnectionDelete.Ref(), SlackSubscriptionManage.Ref(),
			TriggerCreate.Ref(), TriggerDelete.Ref(), TriggerCredentialManage.Ref(), TriggerUpdate.Ref(), TriggerReplay.Ref(), TriggerRetry.Ref(),
			ServiceAccountCreate.Ref(), ServiceAccountUpdate.Ref(), ServiceAccountRoleUpdate.Ref(), ServiceAccountDelete.Ref(),
			TokenCreate.Ref(), TokenDelete.Ref(), TrustPolicyCreate.Ref(), TrustPolicyUpdate.Ref(), TrustPolicyDelete.Ref(),
			TelemetryTokenCreate.Ref(), TerraformStateDelete.Ref(), HelmReleaseWrite.Ref(), HelmReleaseDelete.Ref(),
		}},
		{ID: AppMarketplaceSignup, Title: "Marketplace Signup", Description: "Enroll and launch AWS Marketplace buyers' installs for an app, and nothing else.", Scopes: app, Members: []PermissionRef{MarketplaceSignup.Ref()}},
		{ID: AppDefinitionRead, Title: "Read app definitions", Description: "Read app configuration, branches, secrets, components and builds.", Scopes: app, Members: []PermissionRef{AppConfigRead.Ref(), AppSecretRead.Ref(), AppBranchRead.Ref(), AppSandboxBuildRead.Ref(), ComponentRead.Ref(), ComponentConfigRead.Ref(), ComponentBuildRead.Ref()}},
		{ID: AppDefinitionWrite, Title: "Write app definitions", Description: "Update app definitions, including branch/component deletion and builds; applying configuration or disconnecting a branch additionally checks installs.", Scopes: app, Members: []PermissionRef{AppUpdate.Ref(), AppConfigWrite.Ref(), AppConfigApply.Ref(), AppSecretManage.Ref(), AppBranchWrite.Ref(), AppBranchDelete.Ref(), AppSandboxBuildCreate.Ref(), AppComponentBuildAll.Ref(), ComponentCreate.Ref(), ComponentUpdate.Ref(), ComponentDelete.Ref(), ComponentConfigWrite.Ref(), ComponentBuildCreate.Ref(), ComponentBuildCancel.Ref()}},
		{ID: OrgAccessRead, Title: "Read org credentials", Description: "Inspect service accounts, tokens and trust policies.", Scopes: org, Members: []PermissionRef{ServiceAccountRead.Ref(), TokenRead.Ref(), TrustPolicyRead.Ref()}},
		{ID: OrgReaderCompatibility, Title: "Org Reader compatibility", Description: "Preserve the existing Org Reader ability to connect Slack.", Scopes: org, Members: []PermissionRef{SlackConnectionStart.Ref()}},
		{ID: RunnerProtocol, Title: "Runner protocol", Description: "Operate one runner and inspect and claim its assigned jobs, including execution log append.", Scopes: []ResourceKind{KindRunner}, Members: []PermissionRef{RunnerRead.Ref(), RunnerHealthReport.Ref(), RunnerComponentHealthRead.Ref(), RunnerComponentHealthReport.Ref(), RunnerQueueRead.Ref(), RunnerProcessReport.Ref(), RunnerTelemetryWrite.Ref(), RunnerTelemetryTokenCreate.Ref(), RunnerJobReadOp.Ref(), RunnerJobPlanRead.Ref(), RunnerJobClaim.Ref(), LogStreamAppend.Ref()}},
		{ID: RunnerInstallProtocol, Title: "Runner install protocol", Description: "Access the runner install's execution configuration, state backends and telemetry credentials.", Scopes: []ResourceKind{KindInstall}, Members: []PermissionRef{ExecutionConfigRead.Ref(), TerraformCreate.Ref(), TerraformDelete.Ref(), TerraformRead.Ref(), TerraformLock.Ref(), TerraformStateWrite.Ref(), TerraformStateDelete.Ref(), HelmReleaseRead.Ref(), HelmReleaseWrite.Ref(), HelmReleaseDelete.Ref(), TelemetryTokenCreate.Ref()}},
		{ID: RunnerJobProtocol, Title: "Runner job protocol", Description: "Inspect and report one assigned job.", Scopes: []ResourceKind{KindRunnerJob}, Members: []PermissionRef{RunnerJobReadOp.Ref(), RunnerJobPlanRead.Ref(), RunnerJobReport.Ref()}},
		{ID: JobRunnerProtocol, Title: "Job runner protocol", Description: "Read one runner's settings and simulation templates for job execution.", Scopes: []ResourceKind{KindRunner}, Members: []PermissionRef{RunnerRead.Ref(), RunnerSandboxConfigRead.Ref()}},
		{ID: JobInstallProtocol, Title: "Job install protocol", Description: "Read execution configuration and report action and state changes for the job's install.", Scopes: []ResourceKind{KindInstall}, Members: []PermissionRef{ExecutionConfigRead.Ref(), InstallActionRead.Ref(), ActionRunReport.Ref(), TerraformCreate.Ref(), TerraformDelete.Ref(), TerraformRead.Ref(), TerraformStateWrite.Ref(), TerraformStateDelete.Ref(), TerraformLock.Ref(), HelmReleaseRead.Ref(), HelmReleaseWrite.Ref(), HelmReleaseDelete.Ref()}},
		{ID: StackProtocol, Title: "Stack protocol", Description: "Read and report the owning install's stack configuration and state.", Scopes: []ResourceKind{KindInstall}, Members: []PermissionRef{StackConfigRead.Ref(), StackReport.Ref()}},
		{ID: CollectorProtocol, Title: "Collector protocol", Description: "Read telemetry settings and issue relay credentials for the owning install.", Scopes: []ResourceKind{KindInstall}, Members: []PermissionRef{TelemetrySettingsRead.Ref(), TelemetryTokenCreate.Ref()}},
		{ID: PhoneHomeProtocol, Title: "Phone-home protocol", Description: "Report events for one stack version.", Scopes: []ResourceKind{KindPhoneHome}, Members: []PermissionRef{StackVersionReport.Ref()}},
		{ID: LogWriterProtocol, Title: "Log writer protocol", Description: "Append records to one log stream.", Scopes: []ResourceKind{KindLogStream}, Members: []PermissionRef{LogStreamAppend.Ref()}},
	}
}

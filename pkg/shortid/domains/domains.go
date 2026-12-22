package domains

import (
	"strings"

	"github.com/nuonco/nuon/pkg/shortid"
)

func NewAppID() string {
	return shortid.NewNanoID("app")
}

func NewTriggerID() string            { return shortid.NewNanoID("trg") }
func NewTriggerSecretID() string      { return shortid.NewNanoID("trs") }
func NewTriggerEventID() string       { return shortid.NewNanoID("tre") }
func NewTriggerRuleID() string        { return shortid.NewNanoID("ear") }
func NewEventDispatchID() string      { return shortid.NewNanoID("edp") }
func NewEventRunbookWaiterID() string { return shortid.NewNanoID("erw") }

func NewAppCfgID() string {
	return shortid.NewNanoID("apc")
}

func NewTemporalPayload() string {
	return shortid.NewNanoID("tpp")
}

func NewAppBranchID() string {
	return shortid.NewNanoID("abr")
}

func NewAppBundleID() string {
	return shortid.NewNanoID("abb")
}

func NewAWSMarketplaceChangeSetID() string {
	return shortid.NewNanoID("mcs")
}

func NewAWSMarketplaceListingID() string {
	return shortid.NewNanoID("mpl")
}

func NewAWSMarketplaceRunnerImageID() string {
	return shortid.NewNanoID("mri")
}

func NewAWSMarketplaceTemplateRevisionID() string {
	return shortid.NewNanoID("mtr")
}

func NewAppBranchConfigID() string {
	return shortid.NewNanoID("abc")
}

func NewAppBranchInstallGroupID() string {
	return shortid.NewNanoID("aig")
}

func NewAppBranchRunID() string {
	return shortid.NewNanoID("arn")
}

func NewAppBranchRunComparisonID() string {
	return shortid.NewNanoID("arc")
}

func NewAppBranchRunPreviewID() string {
	return shortid.NewNanoID("abp")
}

func NewInstallAppConfigVersionID() string {
	return shortid.NewNanoID("icu")
}

func NewInstallGroupRunID() string {
	return shortid.NewNanoID("igr")
}

func NewInstallAppBranchConnectionID() string {
	return shortid.NewNanoID("ibc")
}

func NewAccountID() string {
	return shortid.NewNanoID("acc")
}

func NewIdentityProviderID() string {
	return shortid.NewNanoID("idp")
}

func NewAccountIdentityID() string {
	return shortid.NewNanoID("aid")
}

func NewOIDCTrustPolicyID() string {
	return shortid.NewNanoID("otr")
}

func NewOIDCExchangedTokenID() string {
	return shortid.NewNanoID("oet")
}

func NewDeviceAuthorizationID() string {
	return shortid.NewNanoID("dau")
}

func NewDeviceCodeID() string {
	return shortid.NewNanoID("dco")
}

func NewOAuthClientID() string {
	return shortid.NewNanoID("oac")
}

func NewOAuthAuthorizationCodeID() string {
	return shortid.NewNanoID("ocd")
}

func NewOAuthRefreshTokenID() string {
	return shortid.NewNanoID("ort")
}

func NewOrgSignupOfferID() string {
	return shortid.NewNanoID("oso")
}

func NewAccountPolicyID() string {
	return shortid.NewNanoID("acp")
}

func NewRoleID() string {
	return shortid.NewNanoID("rol")
}

func NewRoleBindingID() string {
	return shortid.NewNanoID("rbd")
}

func NewInstallerID() string {
	return shortid.NewNanoID("int")
}

func NewAppSecretID() string {
	return shortid.NewNanoID("aps")
}

func NewArtifactID() string {
	return shortid.NewNanoID("art")
}

func NewAWSAccountID() string {
	return shortid.NewNanoID("aws")
}

func NewCloudConnectionID() string {
	return shortid.NewNanoID("clc")
}

func NewImageRepositoryID() string {
	return shortid.NewNanoID("imr")
}

func NewInstallStackID() string {
	return shortid.NewNanoID("ist")
}

func NewInstallStateID() string {
	return shortid.NewNanoID("isa")
}

func NewInstallStackVersionID() string {
	return shortid.NewNanoID("isv")
}

func NewInstallStackVersionRunID() string {
	return shortid.NewNanoID("isr")
}

func NewAzureAccountID() string {
	return shortid.NewNanoID("azu")
}

func NewGCPAccountID() string {
	return shortid.NewNanoID("gcp")
}

func NewBuildID() string {
	return shortid.NewNanoID("bld")
}

func NewCanaryID() string {
	return shortid.NewNanoID("can")
}

func NewInfraTestID() string {
	return shortid.NewNanoID("its")
}

func NewConfigID() string {
	return shortid.NewNanoID("cfg")
}

func NewInstallComponentID() string {
	return shortid.NewNanoID("inc")
}

func NewInstallSandboxID() string {
	return shortid.NewNanoID("isb")
}

func NewComponentID() string {
	return shortid.NewNanoID("cmp")
}

func NewActionID() string {
	return shortid.NewNanoID("act")
}

func NewActionWorkflowID() string {
	return shortid.NewNanoID("acw")
}

func NewInstallActionWorkflowConfigID() string {
	return shortid.NewNanoID("iaw")
}

func NewActionWorkflowConfigID() string {
	return shortid.NewNanoID("acc")
}

func NewActionWorkflowStepConfigID() string {
	return shortid.NewNanoID("acs")
}

func NewActionWorkflowTriggerConfigID() string {
	return shortid.NewNanoID("act")
}

func NewActionRunID() string {
	return shortid.NewNanoID("acr")
}

func NewDeploymentID() string {
	return shortid.NewNanoID("dpl")
}

func NewDeployID() string {
	return shortid.NewNanoID("dpl")
}

func NewDomainID() string {
	return shortid.NewNanoID("dom")
}

func NewEventID() string {
	return shortid.NewNanoID("eve")
}

func NewInstallActionWorkflowRunID() string {
	return shortid.NewNanoID("iar")
}

func NewNotebookID() string {
	return shortid.NewNanoID("nbk")
}

func NewNotebookCellID() string {
	return shortid.NewNanoID("nbc")
}

func NewNotebookCellRunID() string {
	return shortid.NewNanoID("nbr")
}

func NewRunnerOperationID() string {
	return shortid.NewNanoID("rop")
}

func NewSandboxRunID() string {
	return shortid.NewNanoID("sbr")
}

func NewInstallID() string {
	return shortid.NewNanoID("inl")
}

func NewInstallReconcileCycleID() string {
	return shortid.NewNanoID("rcy")
}

func NewInstallConfigID() string {
	return shortid.NewNanoID("icg")
}

func NewInstallInputSnapshotID() string {
	return shortid.NewNanoID("iis")
}

func NewAppRepoID() string {
	return shortid.NewNanoID("apr")
}

func NewWorkflowID() string {
	return shortid.NewNanoID("inw")
}

func NewWorkflowStepID() string {
	return shortid.NewNanoID("iws")
}

func NewWorkflowStepGroupID() string {
	return shortid.NewNanoID("wsg")
}

func NewWorkflowStepApprovalID() string {
	return shortid.NewNanoID("waa")
}

func NewWorkflowStepApprovalResponseID() string {
	return shortid.NewNanoID("war")
}

func NewWorkflowRunID() string {
	return shortid.NewNanoID("wfr")
}

func NewInstanceID() string {
	return shortid.NewNanoID("ins")
}

func NewMigrationID() string {
	return shortid.NewNanoID("mig")
}

func NewHealthCheck() string {
	return shortid.NewNanoID("hlt")
}

func NewNotificationsID() string {
	return shortid.NewNanoID("ntf")
}

func NewWebhookID() string {
	return shortid.NewNanoID("whk")
}

func NewOrgID() string {
	return shortid.NewNanoID("org")
}

func NewOtelTraceID() string {
	return shortid.NewNanoID("trc")
}

func NewOtelLogID() string {
	return shortid.NewNanoID("log")
}

func NewOtelMetricSumID() string {
	return shortid.NewNanoID("msu")
}

func NewOtelMetricGaugeID() string {
	return shortid.NewNanoID("mga")
}

func NewOtelMetricHistogramID() string {
	return shortid.NewNanoID("mhi")
}

func NewOtelMetricExponentialHistogramID() string {
	return shortid.NewNanoID("meh")
}

func NewOtelMetricSummaryID() string {
	return shortid.NewNanoID("msr")
}

func NewRunnerID() string {
	return shortid.NewNanoID("run")
}

func NewLogStreamID() string {
	return shortid.NewNanoID("log")
}

func IsRunnerID(val string) bool {
	if !shortid.IsShortID(val) {
		return false
	}

	if !strings.HasPrefix(val, "run") {
		return false
	}

	return true
}

func NewRunnerHealthCheckID() string {
	return shortid.NewNanoID("hlt")
}

func NewRunnerHeartBeatID() string {
	return shortid.NewNanoID("hrt")
}

func NewRunnerJobID() string {
	return shortid.NewNanoID("job")
}

func NewQueueID() string {
	return shortid.NewNanoID("que")
}

func NewQueueSignalID() string {
	return shortid.NewNanoID("qsi")
}

func NewQueueEmitterID() string {
	return shortid.NewNanoID("qem")
}

func NewOCIArtifactID() string {
	return shortid.NewNanoID("oci")
}

func NewTerraformWorkspaceID() string {
	return shortid.NewNanoID("tfw")
}

func NewTerraformWorkspaceLockID() string {
	return shortid.NewNanoID("tfl")
}

func NewTerraformWorkspaceStateID() string {
	return shortid.NewNanoID("tfs")
}

func NewTerraformWorkspaceStateJSONID() string {
	return shortid.NewNanoID("tfj")
}

func NewRunnerGroupID() string {
	return shortid.NewNanoID("rgr")
}

func NewRunnerGroupSettingsID() string {
	return shortid.NewNanoID("rgs")
}

func NewRunnerCloudIdentityID() string {
	return shortid.NewNanoID("rci")
}

func NewRunnerAuthUsedSignatureID() string {
	return shortid.NewNanoID("rus")
}

func NewVCSConnectionID() string {
	return shortid.NewNanoID("vcs")
}

func NewVCSCommitID() string {
	return shortid.NewNanoID("vcc")
}

func NewVCSEventID() string {
	return shortid.NewNanoID("vce")
}

func NewGithubEventID() string {
	return shortid.NewNanoID("ghe")
}

func NewVCSConnectionEventID() string {
	return shortid.NewNanoID("vcx")
}

func NewVCSWebhookSubscriptionID() string {
	return shortid.NewNanoID("vws")
}

func NewVCSID() string {
	return shortid.NewNanoID("vcs")
}

func NewSandboxID() string {
	return shortid.NewNanoID("snb")
}

func NewSandboxReleaseID() string {
	return shortid.NewNanoID("snr")
}

func NewSecretID() string {
	return shortid.NewNanoID("sec")
}

func NewUserTokenID() string {
	return shortid.NewNanoID("tok")
}

func NewIntegrationUserID() string {
	return shortid.NewNanoID("int")
}

func NewReleaseID() string {
	return shortid.NewNanoID("rel")
}

func NewUserID() string {
	return shortid.NewNanoID("usr")
}

func NewWaitListID() string {
	return shortid.NewNanoID("wtl")
}

func NewHelmChartID() string {
	return shortid.NewNanoID("hmc")
}

func NewEndpointAuditID() string {
	return shortid.NewNanoID("epa")
}

func NewPolicyValidationID() string {
	return shortid.NewNanoID("pvl")
}

func NewPolicyReportID() string {
	return shortid.NewNanoID("pvr")
}

func NewOnboardingID() string {
	return shortid.NewNanoID("obd")
}

func NewBlobID() string {
	return shortid.NewNanoID("blb")
}

func NewTemporalBlob() string {
	return shortid.NewNanoID("tpb")
}

func NewRunnerProcessID() string {
	return shortid.NewNanoID("rpr")
}

func NewRunnerProcessShutdownID() string {
	return shortid.NewNanoID("rps")
}

func NewSandboxModeConfigID() string {
	return shortid.NewNanoID("sbc")
}

func NewSandboxModeSignalConfigID() string {
	return shortid.NewNanoID("ssc")
}

func NewSlackInstallationID() string {
	return shortid.NewNanoID("sli")
}

func NewSlackOrgLinkID() string {
	return shortid.NewNanoID("slo")
}

func NewSlackChannelSubscriptionID() string {
	return shortid.NewNanoID("slc")
}

func NewSlackThreadAnchorID() string {
	return shortid.NewNanoID("sta")
}

func NewRunbookID() string {
	return shortid.NewNanoID("rbk")
}

func NewRunbookConfigID() string {
	return shortid.NewNanoID("rbc")
}

func NewRunbookTriggerConfigID() string {
	return shortid.NewNanoID("rbt")
}

func NewRunbookStepConfigID() string {
	return shortid.NewNanoID("rbs")
}

func NewRunbookInputID() string {
	return shortid.NewNanoID("rbi")
}

func NewInstallRunbookID() string {
	return shortid.NewNanoID("irb")
}

func NewInstallRunbookRunID() string {
	return shortid.NewNanoID("irr")
}

func NewAppInstallConfigSyncID() string {
	return shortid.NewNanoID("ais")
}

func NewInstallConfigSyncID() string {
	return shortid.NewNanoID("ics")
}

func NewInstallConfigVersionID() string {
	return shortid.NewNanoID("icv")
}

func NewAppInstallsConfigID() string {
	return shortid.NewNanoID("aic")
}

func NewInstallCreationApprovalID() string {
	return shortid.NewNanoID("ica")
}

func NewDLQRecordID() string {
	return shortid.NewNanoID("dlq")
}

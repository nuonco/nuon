package permissions

// Use a caution when a consequence could change a grant decision:
//
//   - Exposing sensitive data or delegating access.
//   - Making destructive or hard-to-undo changes.
//   - Granting surprising powers, such as an Editor tearing down infrastructure.
//
// Writing cautions:
//
//   - Leave routine writes and expected actions in the permission description.
//   - State one concrete consequence in a short "Can ..." sentence.
//   - Reuse the same caution on every operation with that risk, regardless of role.
//   - Keep the code stable so clients can show the caution just once.
var (
	cautionAdhocExecution              = OperationCaution{Code: "adhoc_execution", Description: "Can run arbitrary code on an install."}
	cautionAdminAccess                 = OperationCaution{Code: "admin_access", Description: "Can grant administrator access."}
	cautionAPICredentialIssuance       = OperationCaution{Code: "api_credential_issuance", Description: "Can issue API tokens for admin service accounts."}
	cautionConfigurationAuthoring      = OperationCaution{Code: "configuration_authoring", Description: "Can change what runs on installs when configuration takes effect."}
	cautionExternalAccess              = OperationCaution{Code: "external_access", Description: "Can grant external identities access to the org."}
	cautionInfrastructureTeardown      = OperationCaution{Code: "infrastructure_teardown", Description: "Can tear down infrastructure."}
	cautionInstallRecordDeletion       = OperationCaution{Code: "install_record_deletion", Description: "Can remove install and installed component records."}
	cautionOrgDeletion                 = OperationCaution{Code: "org_deletion", Description: "Can delete the entire org."}
	cautionRawInfrastructureState      = OperationCaution{Code: "raw_infrastructure_state", Description: "Can read raw infrastructure state, which may contain secrets."}
	cautionTriggerCredentialIssuance   = OperationCaution{Code: "trigger_credential_issuance", Description: "Can issue credentials for new triggers."}
	cautionTriggerCredentialManagement = OperationCaution{Code: "trigger_credential_management", Description: "Can reveal or rotate trigger URLs and signing secrets, and revoke signing secrets."}
)

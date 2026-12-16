package viewsql

import (
	_ "embed"
)

//go:embed action_workflow_configs_latest_view_v1.sql
var ActionWorkflowConfigsViewV1 string

//go:embed action_workflow_configs_latest_view_v2.sql
var ActionWorkflowConfigsViewV2 string

//go:embed app_label_keys_view_v1.sql
var AppLabelKeysViewV1 string

//go:embed installs_view_v3.sql
var InstallsViewV3 string

//go:embed installs_view_v4.sql
var InstallsViewV4 string

//go:embed installs_view_v5.sql
var InstallsViewV5 string

//go:embed installs_view_v6.sql
var InstallsViewV6 string

//go:embed installs_view_v7.sql
var InstallsViewV7 string

//go:embed installs_view_v8.sql
var InstallsViewV8 string

//go:embed install_states_view_v1.sql
var InstallStatesViewV1 string

//go:embed drifts_view_v1.sql
var DriftsViewV1 string

//go:embed drifts_view_v2.sql
var DriftsViewV2 string

//go:embed drifts_view_v3.sql
var DriftsViewV3 string

//go:embed drifts_view_v4.sql
var DriftsViewV4 string

//go:embed drifts_view_v5.sql
var DriftsViewV5 string

//go:embed drifts_view_v6.sql
var DriftsViewV6 string

//go:embed install_resource_state_view_v1.sql
var InstallResourceStateViewV1 string

//go:embed drifts_view_v7.sql
var DriftsViewV7 string

//go:embed inputs_drift_view_v1.sql
var InputsDriftViewV1 string

//go:embed install_run_outputs_view_v1.sql
var InstallRunOutputsViewV1 string

//go:embed install_output_change_deploys_view_v1.sql
var InstallOutputChangeDeploysViewV1 string

//go:embed install_producer_outputs_view_v1.sql
var InstallProducerOutputsViewV1 string

//go:embed install_output_drifts_view_v1.sql
var InstallOutputDriftsViewV1 string

//go:embed app_configs_view_v2.sql
var AppConfigViewV2 string

//go:embed app_configs_view_v3.sql
var AppConfigViewV3 string

//go:embed app_branch_configs_view_v1.sql
var AppBranchConfigsViewV1 string

//go:embed app_configs_latest_view_v1.sql
var AppConfigsLatestViewV1 string

//go:embed app_runner_configs_latest_view_v1.sql
var AppRunnerConfigsLatestViewV1 string

//go:embed app_sandbox_configs_latest_view_v1.sql
var AppSandboxConfigsLatestViewV1 string

//go:embed component_config_connections_v1.sql
var ComponentConfigConnectionsV1 string

//go:embed component_config_connections_v2.sql
var ComponentConfigConnectionsV2 string

//go:embed component_config_connections_v3.sql
var ComponentConfigConnectionsV3 string

//go:embed component_config_connections_v4.sql
var ComponentConfigConnectionsV4 string

//go:embed latest_component_config_connections_view_v1.sql
var LatestComponentConfigConnectionsV1 string

//go:embed latest_component_config_connections_view_v2.sql
var LatestComponentConfigConnectionsV2 string

//go:embed install_action_workflow_latest_runs_view_v1.sql
var InstallActionWorkflowLatestRunsViewV1 string

//go:embed install_action_workflow_runs_state_view_v1.sql
var InstallActionWorkflowRunsStateViewV1 string

//go:embed install_sandbox_runs_state_view_v1.sql
var InstallSandboxRunsStateViewV1 string

//go:embed install_sandbox_runs_live_view_v1.sql
var InstallSandboxRunsLiveViewV1 string

//go:embed install_deploys_state_view_v1.sql
var InstallDeploysStateViewV1 string

//go:embed install_stack_versions_live_view_v1.sql
var InstallStackVersionsLiveViewV1 string

//go:embed install_stack_version_runs_state_view_v1.sql
var InstallStackVersionRunsStateViewV1 string

//go:embed install_deploys_latest_view_v1.sql
var InstallDeploysLatestViewV1 string

//go:embed component_config_connections_selected_build_view_v1.sql
var ComponentConfigConnectionsSelectedBuildViewV1 string

//go:embed install_deploys_live_view_v1.sql
var InstallDeploysLiveViewV1 string

//go:embed install_inputs_view_v1.sql
var InstallInputsViewV1 string

//go:embed install_runbook_runs_latest_view_v1.sql
var InstallRunbookRunsLatestViewV1 string

//go:embed runbook_configs_latest_view_v1.sql
var RunbookConfigsLatestViewV1 string

//go:embed runner_health_checks_view_v1.sql
var RunnerHealthCheckViewV1 string

//go:embed runner_health_checks_view_v2.sql
var RunnerHealthCheckViewV2 string

//go:embed runner_jobs_view_v1.sql
var RunnerJobViewV1 string

//go:embed runner_jobs_view_v2.sql
var RunnerJobViewV2 string

//go:embed runner_jobs_view_v3.sql
var RunnerJobViewV3 string

//go:embed runner_settings_v1.sql
var RunnerSettingsV1 string

//go:embed runner_wide_v1.sql
var RunnerWideV1 string

//go:embed psql_table_sizes_v1.sql
var PSQLTableSizesV1 string

//go:embed install_audit_logs_view_v1.sql
var InstallAuditLogsViewV1 string

//go:embed install_audit_logs_view_v2.sql
var InstallAuditLogsViewV2 string

//go:embed ch_table_sizes_v1.sql
var CHTableSizesV1 string

//go:embed terraform_workspace_states_view_v1.sql
var TerraformWorkspaceStatesViewV1 string

//go:embed install_component_resource_states_view_v1.sql
var InstallComponentResourceStatesViewV1 string

//go:embed installs_view_v9.sql
var InstallsViewV9 string

//go:embed installs_fleet_view_v1.sql
var InstallsFleetViewV1 string

//go:embed workflow_step_approvals_pending_view_v1.sql
var WorkflowStepApprovalsPendingViewV1 string

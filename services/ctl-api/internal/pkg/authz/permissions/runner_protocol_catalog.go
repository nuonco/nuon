package permissions

const (
	RunnerHealthReport          OperationID = "runner.health.report"
	RunnerComponentHealthRead   OperationID = "runner.component_health.read"
	RunnerComponentHealthReport OperationID = "runner.component_health.report"
	RunnerQueueRead             OperationID = "runner.queue.read"
	RunnerProcessReport         OperationID = "runner.process.report"
	RunnerTelemetryWrite        OperationID = "runner.telemetry.write"
	RunnerTelemetryTokenCreate  OperationID = "runner.telemetry_token.create"
	RunnerSandboxConfigRead     OperationID = "runner.sandbox_config.read"
	RunnerJobPlanRead           OperationID = "runner_job.plan.read"
	RunnerJobReport             OperationID = "runner_job.report"
	TerraformStateDelete        OperationID = "terraform.state.delete"
	HelmReleaseRead             OperationID = "helm.release.read"
	HelmReleaseWrite            OperationID = "helm.release.write"
	HelmReleaseDelete           OperationID = "helm.release.delete"
)

func RunnerProtocolDefinitions() []OperationDefinition {
	scopes := []ResourceKind{KindOrg, KindApp, KindInstall}
	runnerScopes := []ResourceKind{KindOrg, KindApp, KindInstall, KindRunner}
	jobScopes := []ResourceKind{KindOrg, KindApp, KindInstall, KindRunnerJob}
	runner := []ResourceKind{KindRunner}
	job := []ResourceKind{KindRunnerJob}
	state := []ResourceKind{KindOperation}
	return []OperationDefinition{
		{ID: RunnerHealthReport, Domain: DomainRunners, Title: "Report runner health", Description: "Submit runner health checks, heartbeats and process liveness status.", Scopes: runnerScopes, Targets: runner},
		{ID: RunnerComponentHealthRead, Domain: DomainRunners, Title: "Read component health context", Description: "See which components a runner monitors and the cluster access context it uses.", Scopes: runnerScopes, Targets: runner},
		{ID: RunnerComponentHealthReport, Domain: DomainRunners, Title: "Report component health", Description: "Submit component health status and update cluster access context for an install.", Scopes: runnerScopes, Targets: runner},
		{ID: RunnerQueueRead, Domain: DomainRunners, Title: "Poll runner queue", Description: "List and long-poll all jobs assigned to a runner, including jobs across apps on org build runners.", Scopes: runnerScopes, Targets: runner},
		{ID: RunnerProcessReport, Domain: DomainRunners, Title: "Report runner processes", Description: "Register runner processes and log streams, report status and acknowledge shutdowns. Cannot trigger shutdowns.", Scopes: runnerScopes, Targets: runner},
		{ID: RunnerTelemetryWrite, Domain: DomainRunners, Title: "Submit runner telemetry", Description: "Send runner OpenTelemetry traces and metrics.", Scopes: runnerScopes, Targets: runner},
		{ID: RunnerTelemetryTokenCreate, Domain: DomainRunners, Title: "Issue runner telemetry tokens", Description: "Issue a short-lived telemetry relay token for an install runner.", Scopes: runnerScopes, Targets: runner},
		{ID: RunnerSandboxConfigRead, Domain: DomainRunners, Title: "Read runner sandbox templates", Description: "Load shared sandbox execution templates through a runner. Templates are shared across the platform.", Scopes: runnerScopes, Targets: runner},
		{ID: RunnerJobClaim, Domain: DomainRunners, Title: "Claim runner job credentials", Description: "Exchange a runner credential for an execution token for one available job.", Scopes: []ResourceKind{KindOrg, KindApp, KindInstall, KindRunnerJob, KindRunner}, Targets: job},
		{ID: RunnerJobReport, Domain: DomainRunners, Title: "Report runner job execution", Description: "Start a claimed job and report its status, results and outputs. Cannot cancel jobs or control runners.", Scopes: jobScopes, Targets: job},
		{ID: RunnerJobPlanRead, Domain: DomainRunners, Title: "Read unredacted job plans", Description: "Read the unredacted execution plan needed to run an assigned job. Customer job reads return redacted plans.", Scopes: []ResourceKind{KindOrg, KindApp, KindInstall, KindRunnerJob, KindRunner}, Targets: job},
		{ID: TerraformStateDelete, Domain: DomainInfrastructure, Title: "Delete infrastructure state", Description: "Delete stored workspace JSON state, or call the legacy no-op Terraform state deletion endpoint.", Scopes: scopes, Targets: state},
		{ID: HelmReleaseRead, Domain: DomainInfrastructure, Title: "Read Helm release state", Description: "Read, list and query stored Helm releases for an install.", Scopes: scopes, Targets: state},
		{ID: HelmReleaseWrite, Domain: DomainInfrastructure, Title: "Write Helm release state", Description: "Create or update stored Helm release records and labels.", Scopes: scopes, Targets: state},
		{ID: HelmReleaseDelete, Domain: DomainInfrastructure, Title: "Delete Helm release state", Description: "Delete stored Helm release records.", Scopes: scopes, Targets: state},
	}
}

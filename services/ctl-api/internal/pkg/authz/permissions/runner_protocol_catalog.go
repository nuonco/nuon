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
		{ID: RunnerHealthReport, Domain: DomainRunners, Title: "Report runner health", Description: "Submit runner health checks and heartbeats, including process liveness and credential bookkeeping.", Scopes: runnerScopes, Targets: runner},
		{ID: RunnerComponentHealthRead, Domain: DomainRunners, Title: "Read component health configuration", Description: "Read the runner install's observable components and persisted cluster access context.", Scopes: runnerScopes, Targets: runner},
		{ID: RunnerComponentHealthReport, Domain: DomainRunners, Title: "Report component health", Description: "Submit component health and persist cluster access context for the runner's verified install.", Scopes: runnerScopes, Targets: runner},
		{ID: RunnerQueueRead, Domain: DomainRunners, Title: "Poll runner queue", Description: "Enumerate and long-poll all available jobs assigned to this runner, including jobs across apps on an org-owned build runner. This is not filtered customer job inspection.", Scopes: runnerScopes, Targets: runner},
		{ID: RunnerProcessReport, Domain: DomainRunners, Title: "Report runner processes", Description: "Register processes and their log streams, report lifecycle status and termination, and acknowledge shutdown requests. Does not initiate customer shutdown commands.", Scopes: runnerScopes, Targets: runner},
		{ID: RunnerTelemetryWrite, Domain: DomainRunners, Title: "Submit runner telemetry", Description: "Ingest runner OTLP traces and metrics.", Scopes: runnerScopes, Targets: runner},
		{ID: RunnerTelemetryTokenCreate, Domain: DomainRunners, Title: "Issue runner telemetry token", Description: "Issue the existing short-lived telemetry relay credential for an eligible install-runner service account.", Scopes: runnerScopes, Targets: runner},
		{ID: RunnerSandboxConfigRead, Domain: DomainRunners, Title: "Read runner sandbox configuration", Description: "Load shared sandbox-mode execution templates through a verified runner. Templates are global, not private to the runner's app or install.", Scopes: runnerScopes, Targets: runner},
		{ID: RunnerJobClaim, Domain: DomainRunners, Title: "Claim runner job credential", Description: "Exchange an owning runner credential for an available job's execution token, preserving the existing subject and single-claim guards.", Scopes: []ResourceKind{KindOrg, KindApp, KindInstall, KindRunnerJob, KindRunner}, Targets: job},
		{ID: RunnerJobReport, Domain: DomainRunners, Title: "Report runner job execution", Description: "Start job execution and report status, results and outputs using the job's own credential. Does not grant customer cancellation or runner control.", Scopes: jobScopes, Targets: job},
		{ID: RunnerJobPlanRead, Domain: DomainRunners, Title: "Read execution plan credentials", Description: "Read the unredacted plan needed to execute an assigned job. Customer job inspection returns redacted plans instead.", Scopes: []ResourceKind{KindOrg, KindApp, KindInstall, KindRunnerJob, KindRunner}, Targets: job},
		{ID: TerraformStateDelete, Domain: DomainInfrastructure, Title: "Delete workspace state", Description: "Delete stored workspace JSON state or invoke the legacy no-op Terraform backend deletion endpoint.", Scopes: scopes, Targets: state},
		{ID: HelmReleaseRead, Domain: DomainInfrastructure, Title: "Read Helm release state", Description: "Read, list and query complete Helm releases under a chart's verified owner.", Scopes: scopes, Targets: state},
		{ID: HelmReleaseWrite, Domain: DomainInfrastructure, Title: "Write Helm release state", Description: "Create or update stored Helm release bodies and labels under a chart's verified owner.", Scopes: scopes, Targets: state},
		{ID: HelmReleaseDelete, Domain: DomainInfrastructure, Title: "Delete Helm release state", Description: "Delete stored Helm releases under a chart's verified owner.", Scopes: scopes, Targets: state},
	}
}

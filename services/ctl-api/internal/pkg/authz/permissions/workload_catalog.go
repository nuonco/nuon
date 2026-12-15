package permissions

const (
	ExecutionConfigRead   OperationID = "execution.config.read"
	ActionRunReport       OperationID = "action.run.report"
	StackConfigRead       OperationID = "stack.config.read"
	StackVersionReport    OperationID = "stack.version.report"
	TelemetrySettingsRead OperationID = "telemetry.settings.read"
	TelemetryTokenCreate  OperationID = "telemetry.token.create"
)

func WorkloadDefinitions() []OperationDefinition {
	install := []ResourceKind{KindOrg, KindApp, KindInstall}
	return []OperationDefinition{
		{ID: ExecutionConfigRead, Domain: DomainApps, Title: "Read execution configuration", Description: "Read full app and action configuration on the runner API. Install-scoped workload callers can read configurations from their verified runner's app.", Scopes: install, Targets: []ResourceKind{KindOperation}},
		{ID: ActionRunReport, Domain: DomainActions, Title: "Report action execution", Description: "Update status and duration on an action run step under its verified install and run.", Scopes: install, Targets: []ResourceKind{KindOperation}},
		{ID: StackConfigRead, Domain: DomainInstalls, Title: "Read stack configuration", Description: "Read the full configuration used by an install's stack.", Scopes: install, Targets: []ResourceKind{KindInstall}},
		{ID: StackReport, Domain: DomainInstalls, Title: "Report stack outputs", Description: "Submit stack phone-home results for an install using the existing version and callback validation.", Scopes: install, Targets: []ResourceKind{KindInstall}},
		{ID: StackVersionReport, Domain: DomainInstalls, Title: "Report stack version outputs", Description: "Authenticate the legacy version-specific phone-home callback, subject to its credential and version validation.", Scopes: []ResourceKind{KindOrg, KindApp, KindInstall, KindPhoneHome}, Targets: []ResourceKind{KindPhoneHome}},
		{ID: TelemetrySettingsRead, Domain: DomainObservability, Title: "Read telemetry settings", Description: "Read an install's collector settings without runner credentials or backend secrets.", Scopes: install, Targets: []ResourceKind{KindInstall}},
		{ID: TelemetryTokenCreate, Domain: DomainObservability, Title: "Issue telemetry credentials", Description: "Issue an install-scoped telemetry relay credential with the existing audience and expiry.", Scopes: install, Targets: []ResourceKind{KindInstall}},
	}
}

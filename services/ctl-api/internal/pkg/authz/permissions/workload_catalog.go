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
		{ID: ExecutionConfigRead, Domain: DomainApps, Title: "Read execution configuration", Description: "Read full app and action configuration on the runner API, including app configs for an install's runner.", Scopes: install, Targets: []ResourceKind{KindOperation}},
		{ID: ActionRunReport, Domain: DomainActions, Title: "Report action execution", Description: "Report step status and duration for an action run.", Scopes: install, Targets: []ResourceKind{KindOperation}},
		{ID: StackConfigRead, Domain: DomainInstalls, Title: "Read stack configuration", Description: "Read the full stack configuration used by an install.", Scopes: install, Targets: []ResourceKind{KindInstall}},
		{ID: StackReport, Domain: DomainInstalls, Title: "Report stack outputs", Description: "Report stack outputs and update customer-provided install inputs. Changes can start an input update workflow.", Scopes: install, Targets: []ResourceKind{KindInstall}},
		{ID: StackVersionReport, Domain: DomainInstalls, Title: "Report stack version outputs", Description: "Submit install stack outputs via the legacy version-specific phone-home callback.", Scopes: []ResourceKind{KindOrg, KindApp, KindInstall, KindPhoneHome}, Targets: []ResourceKind{KindPhoneHome}},
		{ID: TelemetrySettingsRead, Domain: DomainObservability, Title: "Read telemetry settings", Description: "Read an install's collector settings without runner credentials or backend secrets.", Scopes: install, Targets: []ResourceKind{KindInstall}},
		{ID: TelemetryTokenCreate, Domain: DomainObservability, Title: "Issue telemetry credentials", Description: "Issue a short-lived install-scoped telemetry relay credential.", Scopes: install, Targets: []ResourceKind{KindInstall}},
	}
}

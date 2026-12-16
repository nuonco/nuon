package permissions

const (
	TriggerRead             OperationID = "trigger.read"
	TriggerCreate           OperationID = "trigger.create"
	TriggerDelete           OperationID = "trigger.delete"
	TriggerCredentialManage OperationID = "trigger.credential.manage"
	TriggerUpdate           OperationID = "trigger.update"
	TriggerReplay           OperationID = "trigger.replay"
	TriggerRetry            OperationID = "trigger.dispatch.retry"
)

func TriggerDefinitions() []OperationDefinition {
	org := []ResourceKind{KindOrg}
	return []OperationDefinition{
		{ID: TriggerRead, Domain: DomainTriggers, Title: "Read triggers and events", Description: "Read org triggers, active rules, event payloads and dispatch history across apps and installs.", Scopes: org, Targets: org},
		{ID: TriggerCreate, Domain: DomainTriggers, Title: "Create triggers", Description: "Create event triggers and issue their initial URL and, when applicable, a Nuon signing secret.", Cautions: []OperationCaution{cautionTriggerCredentialIssuance}, Scopes: org, Targets: org},
		{ID: TriggerDelete, Domain: DomainTriggers, Title: "Delete triggers", Description: "Delete triggers and revoke their credentials. Force deletion can bypass rule references, but active runbook waits still block deletion.", Scopes: org, Targets: org},
		{ID: TriggerCredentialManage, Domain: DomainTriggers, Title: "Manage trigger credentials", Description: "Reveal or rotate trigger URLs and reveal, rotate or revoke Nuon-issued signing secrets.", Cautions: []OperationCaution{cautionTriggerCredentialManagement}, Scopes: org, Targets: org},
		{ID: TriggerUpdate, Domain: DomainTriggers, Title: "Enable or disable triggers", Description: "Enable or disable org event triggers and their configured automation.", Scopes: org, Targets: org},
		{ID: TriggerReplay, Domain: DomainTriggers, Title: "Replay trigger events", Description: "Process a past event using current rules, which may start new work across apps and installs.", Scopes: org, Targets: org},
		{ID: TriggerRetry, Domain: DomainTriggers, Title: "Retry event dispatches", Description: "Retry failed event dispatches using their configured app and install automation.", Scopes: org, Targets: org},
	}
}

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
		{ID: TriggerRead, Domain: DomainTriggers, Title: "Read triggers and events", Description: "Read org triggers, active rules, full event payloads and dispatch metadata across apps and installs.", Scopes: org, Targets: org},
		{ID: TriggerCreate, Domain: DomainTriggers, Title: "Create triggers", Description: "Create triggers for incoming events and issue their initial credentials.", Cautions: []OperationCaution{cautionTriggerCredentialIssuance}, Scopes: org, Targets: org},
		{ID: TriggerDelete, Domain: DomainTriggers, Title: "Delete triggers", Description: "Remove org event ingress and revoke credentials, including force deletion of referenced triggers under existing waiter constraints.", Scopes: org, Targets: org},
		{ID: TriggerCredentialManage, Domain: DomainTriggers, Title: "Manage trigger credentials", Description: "Manage trigger URLs and signing secrets that allow incoming events to start automation.", Cautions: []OperationCaution{cautionTriggerCredentialManagement}, Scopes: org, Targets: org},
		{ID: TriggerUpdate, Domain: DomainTriggers, Title: "Enable or disable triggers", Description: "Enable or disable org ingress and its configured app and install automation.", Scopes: org, Targets: org},
		{ID: TriggerReplay, Domain: DomainTriggers, Title: "Replay org events", Description: "Route a previously accepted event through the org's current rules and waiters, potentially dispatching work across apps and installs.", Scopes: org, Targets: org},
		{ID: TriggerRetry, Domain: DomainTriggers, Title: "Retry event dispatches", Description: "Retry failed dispatches using their configured app and install automation, with the existing accepted-work contract.", Scopes: org, Targets: org},
	}
}

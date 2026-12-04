package permissions

const (
	TriggerRead        OperationID = "trigger.read"
	TriggerCreate      OperationID = "trigger.create"
	TriggerDelete      OperationID = "trigger.delete"
	TriggerCredentials OperationID = "trigger.credentials.manage"
	TriggerUpdate      OperationID = "trigger.update"
	TriggerReplay      OperationID = "trigger.replay"
	TriggerRetry       OperationID = "trigger.dispatch.retry"
)

func TriggerDefinitions() []OperationDefinition {
	org := []ResourceKind{KindOrg}
	return []OperationDefinition{
		{ID: TriggerRead, Title: "Read triggers and events", Description: "Read org triggers, active rules, full event payloads and dispatch metadata across apps and installs.", Scopes: org, Targets: org},
		{ID: TriggerCreate, Title: "Create triggers", Description: "Create org event ingress and its initial credentials.", Cautions: []OperationCaution{{Code: "trigger_credential_issuance", Description: "Includes issuing event-ingress credentials that can dispatch work through configured rules."}}, Scopes: org, Targets: org},
		{ID: TriggerDelete, Title: "Delete triggers", Description: "Remove org event ingress and revoke credentials, including force deletion of referenced triggers under existing waiter constraints.", Scopes: org, Targets: org},
		{ID: TriggerCredentials, Title: "Manage trigger credentials", Description: "Reveal or rotate org event-ingress URLs and signing secrets, or revoke secrets; these credentials can dispatch work through configured rules.", Cautions: []OperationCaution{{Code: "trigger_credential_management", Description: "Includes revealing, rotating, and revoking event-ingress credentials that can dispatch work through configured rules."}}, Scopes: org, Targets: org},
		{ID: TriggerUpdate, Title: "Enable or disable triggers", Description: "Enable or disable org ingress and its configured app and install automation.", Scopes: org, Targets: org},
		{ID: TriggerReplay, Title: "Replay org events", Description: "Route a previously accepted event through the org's current rules and waiters, potentially dispatching work across apps and installs.", Scopes: org, Targets: org},
		{ID: TriggerRetry, Title: "Retry event dispatches", Description: "Retry failed dispatches using their configured app and install automation, with the existing accepted-work contract.", Scopes: org, Targets: org},
	}
}

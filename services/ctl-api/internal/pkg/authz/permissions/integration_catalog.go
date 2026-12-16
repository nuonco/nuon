package permissions

const (
	CloudConnectionRead     OperationID = "cloud_connection.read"
	CloudConnectionCreate   OperationID = "cloud_connection.create"
	CloudConnectionDelete   OperationID = "cloud_connection.delete"
	CloudConnectionVerify   OperationID = "cloud_connection.verify"
	ImageRepositoryRead     OperationID = "image_repository.read"
	ImageRepositoryCreate   OperationID = "image_repository.create"
	ImageRepositoryDelete   OperationID = "image_repository.delete"
	VCSConnectionRead       OperationID = "vcs_connection.read"
	VCSConnectionCreate     OperationID = "vcs_connection.create"
	VCSConnectionDelete     OperationID = "vcs_connection.delete"
	VCSWebhookSubscribe     OperationID = "vcs_webhook.subscribe"
	SlackConnectionRead     OperationID = "slack_connection.read"
	SlackConnectionStart    OperationID = "slack_connection.start"
	SlackConnectionDelete   OperationID = "slack_connection.delete"
	SlackSubscriptionManage OperationID = "slack_subscription.manage"
)

func IntegrationDefinitions() []OperationDefinition {
	org := []ResourceKind{KindOrg}
	return []OperationDefinition{
		{ID: CloudConnectionRead, Domain: DomainIntegrations, Title: "Read cloud connections", Description: "Read org cloud connections, usage counts and setup instructions.", Scopes: org, Targets: org},
		{ID: CloudConnectionCreate, Domain: DomainIntegrations, Title: "Create cloud connections", Description: "Add a cloud connection to the org and trigger provider verification.", Scopes: org, Targets: org},
		{ID: CloudConnectionDelete, Domain: DomainIntegrations, Title: "Delete cloud connections", Description: "Delete cloud connections that are no longer referenced by apps or installs.", Scopes: org, Targets: org},
		{ID: CloudConnectionVerify, Domain: DomainIntegrations, Title: "Verify cloud connections", Description: "Re-verify provider access for an org cloud connection.", Scopes: org, Targets: org},
		{ID: ImageRepositoryRead, Domain: DomainIntegrations, Title: "Read image repositories", Description: "Read org image repository mappings and their linked cloud connections.", Scopes: org, Targets: org},
		{ID: ImageRepositoryCreate, Domain: DomainIntegrations, Title: "Assign image repositories", Description: "Link an image repository to a cloud connection for future builds.", Scopes: org, Targets: org},
		{ID: ImageRepositoryDelete, Domain: DomainIntegrations, Title: "Unassign image repositories", Description: "Remove the link to a cloud connection. Existing cloud permissions and pinned configurations stay in place.", Scopes: org, Targets: org},
		{ID: VCSConnectionRead, Domain: DomainIntegrations, Title: "Read VCS connections", Description: "Read org VCS connections, available repositories and branches, status and webhook subscriptions.", Scopes: org, Targets: org},
		{ID: VCSConnectionCreate, Domain: DomainIntegrations, Title: "Connect VCS", Description: "Connect a VCS provider installation to the org after verifying installation ownership.", Scopes: org, Targets: org},
		{ID: VCSConnectionDelete, Domain: DomainIntegrations, Title: "Delete VCS connections", Description: "Disconnect a VCS connection from the org and optionally uninstall the provider app.", Scopes: org, Targets: org},
		{ID: VCSWebhookSubscribe, Domain: DomainIntegrations, Title: "Subscribe VCS webhooks", Description: "Enable provider webhook delivery for a VCS connection and its branch automation.", Scopes: org, Targets: org},
		{ID: SlackConnectionRead, Domain: DomainIntegrations, Title: "Read Slack connections", Description: "Read Slack workspace links, channels and notification subscriptions.", Scopes: org, Targets: org},
		{ID: SlackConnectionStart, Domain: DomainIntegrations, Title: "Start a Slack connection", Description: "Get a link to start connecting Slack to the org.", Scopes: org, Targets: org},
		{ID: SlackConnectionDelete, Domain: DomainIntegrations, Title: "Disconnect Slack", Description: "Remove a Slack workspace connection and clean up its subscriptions.", Scopes: org, Targets: org},
		{ID: SlackSubscriptionManage, Domain: DomainIntegrations, Title: "Manage Slack subscriptions", Description: "Create, update and delete Slack event subscriptions and their resource filters.", Scopes: org, Targets: org},
	}
}

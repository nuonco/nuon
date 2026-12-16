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
		{ID: CloudConnectionRead, Domain: DomainIntegrations, Title: "Read cloud connections", Description: "Read organization cloud connections, usage counts and generated setup configuration.", Scopes: org, Targets: org},
		{ID: CloudConnectionCreate, Domain: DomainIntegrations, Title: "Create cloud connections", Description: "Create a cloud connection and request its existing provider verification.", Scopes: org, Targets: org},
		{ID: CloudConnectionDelete, Domain: DomainIntegrations, Title: "Delete cloud connections", Description: "Delete unreferenced cloud connections subject to existing usage constraints.", Scopes: org, Targets: org},
		{ID: CloudConnectionVerify, Domain: DomainIntegrations, Title: "Verify cloud connections", Description: "Request provider verification for an organization cloud connection.", Scopes: org, Targets: org},
		{ID: ImageRepositoryRead, Domain: DomainIntegrations, Title: "Read image repositories", Description: "Read organization image repository assignments and their embedded cloud connections.", Scopes: org, Targets: org},
		{ID: ImageRepositoryCreate, Domain: DomainIntegrations, Title: "Assign image repositories", Description: "Assign an image repository to an organization cloud connection for subsequent builds.", Scopes: org, Targets: org},
		{ID: ImageRepositoryDelete, Domain: DomainIntegrations, Title: "Remove image repositories", Description: "Remove repository assignments without revoking existing cloud permissions or pinned configurations.", Scopes: org, Targets: org},
		{ID: VCSConnectionRead, Domain: DomainIntegrations, Title: "Read VCS connections", Description: "Read organization connections, provider repositories and branches, status and shared webhook subscription metadata.", Scopes: org, Targets: org},
		{ID: VCSConnectionCreate, Domain: DomainIntegrations, Title: "Connect VCS", Description: "Connect a provider installation to the selected org after the existing provider ownership check.", Scopes: org, Targets: org},
		{ID: VCSConnectionDelete, Domain: DomainIntegrations, Title: "Delete VCS connections", Description: "Delete organization connections and optionally uninstall the provider app, preserving existing shared-installation effects.", Scopes: org, Targets: org},
		{ID: VCSWebhookSubscribe, Domain: DomainIntegrations, Title: "Subscribe VCS webhooks", Description: "Enable provider event delivery for a connection and its configured automation.", Scopes: org, Targets: org},
		{ID: SlackConnectionRead, Domain: DomainIntegrations, Title: "Read Slack integration", Description: "Read organization installations, provider channels, links and notification subscriptions.", Scopes: org, Targets: org},
		{ID: SlackConnectionStart, Domain: DomainIntegrations, Title: "Connect Slack", Description: "Issue the signed OAuth state used to connect a Slack installation to the organization.", Scopes: org, Targets: org},
		{ID: SlackConnectionDelete, Domain: DomainIntegrations, Title: "Disconnect Slack", Description: "Remove an organization's Slack installation link and its existing subscription cleanup.", Scopes: org, Targets: org},
		{ID: SlackSubscriptionManage, Domain: DomainIntegrations, Title: "Manage Slack subscriptions", Description: "Create, update and delete organization event delivery subscriptions, including their resource filters.", Scopes: org, Targets: org},
	}
}

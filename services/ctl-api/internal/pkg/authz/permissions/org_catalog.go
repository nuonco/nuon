package permissions

const (
	OrgUpdate           OperationID = "org.update"
	OrgDelete           OperationID = "org.delete"
	OrgTelemetryUpdate  OperationID = "org.telemetry.update"
	OrgMembersRead      OperationID = "org.members.read"
	OrgMemberAdd        OperationID = "org.member.add"
	OrgMemberRemove     OperationID = "org.member.remove"
	OrgMemberRoleUpdate OperationID = "org.member.role.update"
	OrgInvitesRead      OperationID = "org.invites.read"
	OrgInviteCreate     OperationID = "org.invite.create"
	OrgInviteRevoke     OperationID = "org.invite.revoke"
	OrgStatsRead        OperationID = "org.stats.read"
	OrgFeaturesRead     OperationID = "org.features.read"
	OrgFeaturesUpdate   OperationID = "org.features.update"
	OrgWebhooksRead     OperationID = "org.webhooks.read"
	OrgWebhookCreate    OperationID = "org.webhook.create"
	OrgWebhookUpdate    OperationID = "org.webhook.update"
	OrgWebhookDelete    OperationID = "org.webhook.delete"
	OnboardingManage    OperationID = "onboarding.manage"
)

func OrgDefinitions() []OperationDefinition {
	org := []ResourceKind{KindOrg}
	return []OperationDefinition{
		{ID: OnboardingManage, Domain: DomainOrganization, Title: "Complete onboarding", Description: "Create and configure apps and installs through the account's onboarding session in this org, including queued setup work.", Scopes: org, Targets: org},
		{ID: OrgUpdate, Domain: DomainOrganization, Title: "Update org", Description: "Update organization metadata and settings.", Scopes: org, Targets: org},
		{ID: OrgDelete, Domain: DomainOrganization, Title: "Delete org", Description: "Delete an org and clean up its resources once deletion requirements are met.", Cautions: []OperationCaution{cautionOrgDeletion}, Scopes: org, Targets: org},
		{ID: OrgTelemetryUpdate, Domain: DomainObservability, Title: "Update org telemetry", Description: "Change organization telemetry and relay settings.", Scopes: org, Targets: org},
		{ID: OrgMembersRead, Domain: DomainAccess, Title: "Read org members", Description: "Read organization accounts and member role metadata.", Scopes: org, Targets: org},
		{ID: OrgMemberAdd, Domain: DomainAccess, Title: "Add org membership", Description: "Use the existing self-membership endpoint, including its org-admin assignment.", Cautions: []OperationCaution{cautionAdminAccess}, Scopes: org, Targets: org},
		{ID: OrgMemberRemove, Domain: DomainAccess, Title: "Remove org members", Description: "Remove a member's organization bindings and clean up their organization credentials.", Scopes: org, Targets: org},
		{ID: OrgMemberRoleUpdate, Domain: DomainAccess, Title: "Change member roles", Description: "Change other members' role assignments while retaining at least one org admin.", Cautions: []OperationCaution{cautionAdminAccess}, Scopes: org, Targets: org},
		{ID: OrgInvitesRead, Domain: DomainAccess, Title: "Read org invites", Description: "Read organization invitations and their roles.", Scopes: org, Targets: org},
		{ID: OrgInviteCreate, Domain: DomainAccess, Title: "Invite org members", Description: "Create or resend invitations for existing assignable team roles.", Cautions: []OperationCaution{cautionAdminAccess}, Scopes: org, Targets: org},
		{ID: OrgInviteRevoke, Domain: DomainAccess, Title: "Revoke org invites", Description: "Revoke pending invitations.", Scopes: org, Targets: org},
		{ID: OrgStatsRead, Domain: DomainOrganization, Title: "Read org statistics", Description: "Read organization-wide app and install aggregates.", Scopes: org, Targets: org},
		{ID: OrgFeaturesRead, Domain: DomainOrganization, Title: "Read org features", Description: "Read available and enabled organization features. App and install bindings also grant it for their org.", Scopes: []ResourceKind{KindOrg, KindApp, KindInstall}, Targets: org},
		{ID: OrgFeaturesUpdate, Domain: DomainOrganization, Title: "Update org features", Description: "Change user-manageable organization features subject to existing feature eligibility.", Scopes: org, Targets: org},
		{ID: OrgWebhooksRead, Domain: DomainIntegrations, Title: "Read org webhooks", Description: "Read organization webhook configuration and destinations.", Scopes: org, Targets: org},
		{ID: OrgWebhookCreate, Domain: DomainIntegrations, Title: "Create org webhooks", Description: "Create webhook delivery destinations for organization events.", Scopes: org, Targets: org},
		{ID: OrgWebhookUpdate, Domain: DomainIntegrations, Title: "Update org webhooks", Description: "Change organization webhook destinations and event subscriptions.", Scopes: org, Targets: org},
		{ID: OrgWebhookDelete, Domain: DomainIntegrations, Title: "Delete org webhooks", Description: "Delete organization webhook delivery configuration.", Scopes: org, Targets: org},
	}
}

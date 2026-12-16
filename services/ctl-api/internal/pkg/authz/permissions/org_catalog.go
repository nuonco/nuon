package permissions

const (
	OrgUpdate          OperationID = "org.update"
	OrgDelete          OperationID = "org.delete"
	OrgTelemetryUpdate OperationID = "org.telemetry.update"
	MemberRead         OperationID = "member.read"
	MemberJoin         OperationID = "member.join"
	MemberRemove       OperationID = "member.remove"
	MemberRoleUpdate   OperationID = "member.role.update"
	InviteRead         OperationID = "invite.read"
	InviteCreate       OperationID = "invite.create"
	InviteRevoke       OperationID = "invite.revoke"
	OrgStatsRead       OperationID = "org.stats.read"
	OrgFeaturesRead    OperationID = "org.features.read"
	OrgFeaturesUpdate  OperationID = "org.features.update"
	WebhookRead        OperationID = "webhook.read"
	WebhookCreate      OperationID = "webhook.create"
	WebhookUpdate      OperationID = "webhook.update"
	WebhookDelete      OperationID = "webhook.delete"
	OnboardingManage   OperationID = "onboarding.manage"
)

func OrgDefinitions() []OperationDefinition {
	org := []ResourceKind{KindOrg}
	return []OperationDefinition{
		{ID: OnboardingManage, Domain: DomainOrganization, Title: "Complete onboarding", Description: "Create and configure apps and installs through the org onboarding flow.", Scopes: org, Targets: org},
		{ID: OrgUpdate, Domain: DomainOrganization, Title: "Update org", Description: "Change org name, metadata and general settings.", Scopes: org, Targets: org},
		{ID: OrgDelete, Domain: DomainOrganization, Title: "Delete org", Description: "Delete the org and clean up its resources once deletion prerequisites are met.", Cautions: []OperationCaution{cautionOrgDeletion}, Scopes: org, Targets: org},
		{ID: OrgTelemetryUpdate, Domain: DomainObservability, Title: "Update org telemetry", Description: "Change org telemetry and relay settings.", Scopes: org, Targets: org},
		{ID: MemberRead, Domain: DomainAccess, Title: "Read members", Description: "Read org members and their assigned roles.", Scopes: org, Targets: org},
		{ID: MemberJoin, Domain: DomainAccess, Title: "Join the org as an admin", Description: "Add your own account as an Org Admin. You must also be allowed to grant that role.", Cautions: []OperationCaution{cautionAdminAccess}, Scopes: org, Targets: org},
		{ID: MemberRemove, Domain: DomainAccess, Title: "Remove members", Description: "Remove a member's org access and revoke their org credentials.", Scopes: org, Targets: org},
		{ID: MemberRoleUpdate, Domain: DomainAccess, Title: "Change member roles", Description: "Change other members' role assignments while keeping at least one Org Admin.", Cautions: []OperationCaution{cautionAdminAccess}, Scopes: org, Targets: org},
		{ID: InviteRead, Domain: DomainAccess, Title: "Read invites", Description: "Read pending org invitations and their assigned roles.", Scopes: org, Targets: org},
		{ID: InviteCreate, Domain: DomainAccess, Title: "Invite members", Description: "Create or resend invitations for assignable org roles.", Cautions: []OperationCaution{cautionAdminAccess}, Scopes: org, Targets: org},
		{ID: InviteRevoke, Domain: DomainAccess, Title: "Revoke invites", Description: "Cancel pending org invitations so they can no longer be accepted.", Scopes: org, Targets: org},
		{ID: OrgStatsRead, Domain: DomainOrganization, Title: "Read org statistics", Description: "Read org-wide app and install counts and usage summaries.", Scopes: org, Targets: org},
		{ID: OrgFeaturesRead, Domain: DomainOrganization, Title: "Read org features", Description: "Read available and enabled org feature flags. App and install bindings also grant this for their org.", Scopes: []ResourceKind{KindOrg, KindApp, KindInstall}, Targets: org},
		{ID: OrgFeaturesUpdate, Domain: DomainOrganization, Title: "Update org features", Description: "Enable or disable self-service org feature flags.", Scopes: org, Targets: org},
		{ID: WebhookRead, Domain: DomainIntegrations, Title: "Read webhooks", Description: "Read org webhook destinations and event subscriptions.", Scopes: org, Targets: org},
		{ID: WebhookCreate, Domain: DomainIntegrations, Title: "Create webhooks", Description: "Create outbound webhook destinations for org events.", Scopes: org, Targets: org},
		{ID: WebhookUpdate, Domain: DomainIntegrations, Title: "Update webhooks", Description: "Change outbound webhook destinations and event subscriptions.", Scopes: org, Targets: org},
		{ID: WebhookDelete, Domain: DomainIntegrations, Title: "Delete webhooks", Description: "Remove outbound webhook destinations and stop event delivery to them.", Scopes: org, Targets: org},
	}
}

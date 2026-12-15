package permissions

const (
	RolesRead                OperationID = "role.read"
	ServiceAccountsRead      OperationID = "service_account.read"
	ServiceAccountCreate     OperationID = "service_account.create"
	ServiceAccountUpdate     OperationID = "service_account.update"
	ServiceAccountRoleUpdate OperationID = "service_account.role.update"
	ServiceAccountDelete     OperationID = "service_account.delete"
	TokensRead               OperationID = "token.read"
	TokenCreate              OperationID = "token.create"
	TokenDelete              OperationID = "token.delete"
	TrustPoliciesRead        OperationID = "trust_policy.read"
	TrustPolicyCreate        OperationID = "trust_policy.create"
	TrustPolicyUpdate        OperationID = "trust_policy.update"
	TrustPolicyDelete        OperationID = "trust_policy.delete"
)

func AccessDefinitions() []OperationDefinition {
	org := []ResourceKind{KindOrg}
	return []OperationDefinition{
		{ID: RolesRead, Domain: DomainAccess, Title: "Read roles", Description: "List the org's roles and assignment contexts.", Scopes: org, Targets: org},
		{ID: ServiceAccountsRead, Domain: DomainAccess, Title: "Read service accounts", Description: "List org service accounts, their roles and managed ownership metadata.", Scopes: org, Targets: org},
		{ID: ServiceAccountCreate, Domain: DomainAccess, Title: "Create service accounts", Description: "Create service accounts with an assignable org role.", Cautions: []OperationCaution{cautionAdminAccess}, Scopes: org, Targets: org},
		{ID: ServiceAccountUpdate, Domain: DomainAccess, Title: "Update service accounts", Description: "Rename user-managed service accounts in the org.", Scopes: org, Targets: org},
		{ID: ServiceAccountRoleUpdate, Domain: DomainAccess, Title: "Assign service account roles", Description: "Change role assignments for user-managed service accounts.", Cautions: []OperationCaution{cautionAdminAccess}, Scopes: org, Targets: org},
		{ID: ServiceAccountDelete, Domain: DomainAccess, Title: "Remove service accounts", Description: "Remove user-managed service accounts from the org and invalidate their existing credentials.", Scopes: org, Targets: org},
		{ID: TokensRead, Domain: DomainAccess, Title: "Read API token metadata", Description: "List org API token metadata without token secrets.", Scopes: org, Targets: org},
		{ID: TokenCreate, Domain: DomainAccess, Title: "Issue API tokens", Description: "Issue service account tokens or use the legacy personal token flow.", Cautions: []OperationCaution{cautionAPICredentialIssuance}, Scopes: org, Targets: org},
		{ID: TokenDelete, Domain: DomainAccess, Title: "Revoke API tokens", Description: "Revoke org API tokens, including dedicated-account cleanup on the deprecated endpoint.", Scopes: org, Targets: org},
		{ID: TrustPoliciesRead, Domain: DomainAccess, Title: "Read federation trust policies", Description: "Read the org's OIDC issuers, subjects and role configuration.", Scopes: org, Targets: org},
		{ID: TrustPolicyCreate, Domain: DomainAccess, Title: "Create federation trust policies", Description: "Authorize external subjects to obtain credentials with an assignable org role.", Cautions: []OperationCaution{cautionExternalAccess}, Scopes: org, Targets: org},
		{ID: TrustPolicyUpdate, Domain: DomainAccess, Title: "Update federation trust policies", Description: "Change external subjects, issuers and assignable roles for org federation.", Cautions: []OperationCaution{cautionExternalAccess}, Scopes: org, Targets: org},
		{ID: TrustPolicyDelete, Domain: DomainAccess, Title: "Delete federation trust policies", Description: "Remove org federation trust and revoke its credentials.", Scopes: org, Targets: org},
	}
}

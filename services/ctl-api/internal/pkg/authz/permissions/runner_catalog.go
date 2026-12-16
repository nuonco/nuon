package permissions

const (
	RunnerRead           OperationID = "runner.read"
	RunnerControl        OperationID = "runner.control"
	RunnerSettingsUpdate OperationID = "runner.settings.update"
	RunnerTokenPrune     OperationID = "runner.token.prune"
	TerraformRead        OperationID = "terraform.read"
	TerraformCreate      OperationID = "terraform.create"
	TerraformDelete      OperationID = "terraform.delete"
	TerraformLock        OperationID = "terraform.lock"
	TerraformStateWrite  OperationID = "terraform.state.write"
)

func RunnerDefinitions() []OperationDefinition {
	scopes := []ResourceKind{KindOrg, KindApp, KindInstall}
	targets := []ResourceKind{KindRunner}
	return []OperationDefinition{
		{ID: RunnerRead, Domain: DomainRunners, Title: "Read runners", Description: "Read runners, settings, processes, health checks and heartbeats.", Scopes: []ResourceKind{KindOrg, KindApp, KindInstall, KindRunner}, Targets: targets},
		{ID: RunnerControl, Domain: DomainRunners, Title: "Control runners", Description: "Restart, update or shut down runners and their running processes.", Scopes: scopes, Targets: targets},
		{ID: RunnerSettingsUpdate, Domain: DomainRunners, Title: "Update runner settings", Description: "Update runner group settings for current and future runners.", Scopes: scopes, Targets: targets},
		{ID: RunnerTokenPrune, Domain: DomainRunners, Title: "Prune runner credentials", Description: "Revoke runner tokens older than the newest token, even if they are still in use.", Scopes: scopes, Targets: targets},
		{ID: TerraformRead, Domain: DomainInfrastructure, Title: "Read infrastructure state", Description: "Read workspaces, locks and the full history of Terraform and Pulumi state.", Cautions: []OperationCaution{cautionRawInfrastructureState}, Scopes: scopes, Targets: []ResourceKind{KindOperation}},
		{ID: TerraformCreate, Domain: DomainInfrastructure, Title: "Create infrastructure workspaces", Description: "Create a Terraform or Pulumi state workspace.", Scopes: scopes, Targets: []ResourceKind{KindOperation}},
		{ID: TerraformDelete, Domain: DomainInfrastructure, Title: "Delete infrastructure workspaces", Description: "Remove a Terraform or Pulumi state workspace from active use.", Scopes: scopes, Targets: []ResourceKind{KindOperation}},
		{ID: TerraformLock, Domain: DomainInfrastructure, Title: "Lock infrastructure workspaces", Description: "Lock and unlock state workspaces during infrastructure operations.", Scopes: scopes, Targets: []ResourceKind{KindOperation}},
		{ID: TerraformStateWrite, Domain: DomainInfrastructure, Title: "Write infrastructure state", Description: "Write raw Terraform or Pulumi state directly to a workspace.", Scopes: scopes, Targets: []ResourceKind{KindOperation}},
	}
}

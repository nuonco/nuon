package permissions

const (
	RunnerInspect        OperationID = "runner.inspect"
	RunnerControl        OperationID = "runner.control"
	RunnerSettingsUpdate OperationID = "runner.settings.update"
	RunnerTokensPrune    OperationID = "runner.tokens.prune"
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
		{ID: RunnerInspect, Domain: DomainRunners, Title: "Inspect runners", Description: "Read runners, settings, processes, health and heartbeats under the runner group's verified org or install owner.", Scopes: []ResourceKind{KindOrg, KindApp, KindInstall, KindRunner}, Targets: targets},
		{ID: RunnerControl, Domain: DomainRunners, Title: "Control runners", Description: "Shut down processes and manage runner instances, including restart, update and VM shutdown.", Scopes: scopes, Targets: targets},
		{ID: RunnerSettingsUpdate, Domain: DomainRunners, Title: "Update runner settings", Description: "Update the owned runner group's settings, affecting its current and future runners.", Scopes: scopes, Targets: targets},
		{ID: RunnerTokensPrune, Domain: DomainRunners, Title: "Prune runner credentials", Description: "Revoke old credentials for an owned runner using the existing token retention rules.", Scopes: scopes, Targets: targets},
		{ID: TerraformRead, Domain: DomainInfrastructure, Title: "Read Terraform state", Description: "Read workspaces, locks and the full history of Terraform and Pulumi state.", Cautions: []OperationCaution{cautionRawInfrastructureState}, Scopes: scopes, Targets: []ResourceKind{KindOperation}},
		{ID: TerraformCreate, Domain: DomainInfrastructure, Title: "Create Terraform workspaces", Description: "Create a workspace for a verified owner.", Scopes: scopes, Targets: []ResourceKind{KindOperation}},
		{ID: TerraformDelete, Domain: DomainInfrastructure, Title: "Delete Terraform workspaces", Description: "Delete a workspace and its existing state cleanup.", Scopes: scopes, Targets: []ResourceKind{KindOperation}},
		{ID: TerraformLock, Domain: DomainInfrastructure, Title: "Lock Terraform workspaces", Description: "Lock and unlock workspaces using the existing lock ownership contract.", Scopes: scopes, Targets: []ResourceKind{KindOperation}},
		{ID: TerraformStateWrite, Domain: DomainInfrastructure, Title: "Write Terraform state", Description: "Write raw Terraform backend state or JSON/Pulumi state to an owned workspace.", Scopes: scopes, Targets: []ResourceKind{KindOperation}},
	}
}

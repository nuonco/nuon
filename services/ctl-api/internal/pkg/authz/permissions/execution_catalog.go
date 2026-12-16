package permissions

const (
	ActionRead          OperationID = "action.read"
	ActionCreate        OperationID = "action.create"
	ActionUpdate        OperationID = "action.update"
	ActionDelete        OperationID = "action.delete"
	ActionConfigWrite   OperationID = "action.config.write"
	InstallActionRead   OperationID = "install.action.read"
	ActionAdhocExecute  OperationID = "action.adhoc.execute"
	ActionRunLogsDelete OperationID = "action.run.logs.delete"
	RunbookRead         OperationID = "runbook.read"
	RunbookCreate       OperationID = "runbook.create"
	RunbookUpdate       OperationID = "runbook.update"
	RunbookDelete       OperationID = "runbook.delete"
	RunbookConfigWrite  OperationID = "runbook.config.write"
	InstallRunbookRead  OperationID = "install.runbook.read"
	NotebookRead        OperationID = "notebook.read"
	NotebookCreate      OperationID = "notebook.create"
	NotebookUpdate      OperationID = "notebook.update"
	NotebookDelete      OperationID = "notebook.delete"
	NotebookExecute     OperationID = "notebook.execute"
)

func ExecutionDefinitions() []OperationDefinition {
	app := []ResourceKind{KindOrg, KindApp}
	install := []ResourceKind{KindOrg, KindApp, KindInstall}
	definition := []ResourceKind{KindApp, KindOperation}
	execution := []ResourceKind{KindInstall, KindOperation}
	return []OperationDefinition{
		{ID: ActionRead, Domain: DomainActions, Title: "Read action definitions", Description: "Read app action definitions, labels and configured scripts.", Scopes: app, Targets: definition},
		{ID: ActionCreate, Domain: DomainActions, Title: "Create action definitions", Description: "Create reusable action definitions in an app.", Scopes: app, Targets: []ResourceKind{KindApp}},
		{ID: ActionUpdate, Domain: DomainActions, Title: "Update action definitions", Description: "Update action names, metadata and labels.", Scopes: app, Targets: definition},
		{ID: ActionDelete, Domain: DomainActions, Title: "Delete action definitions", Description: "Delete app action definitions and clean up their configuration.", Scopes: app, Targets: definition},
		{ID: ActionConfigWrite, Domain: DomainActions, Title: "Write action code", Description: "Author executable action scripts and automatic triggers for an app.", Cautions: []OperationCaution{cautionConfigurationAuthoring}, Scopes: app, Targets: definition},
		{ID: InstallActionRead, Domain: DomainActions, Title: "Read install actions", Description: "Read installed actions, runs, steps, configurations and linked log metadata.", Scopes: install, Targets: execution},
		{ID: ActionAdhocExecute, Domain: DomainActions, Title: "Run ad hoc actions", Description: "Submit and execute arbitrary action code on an install.", Cautions: []OperationCaution{cautionAdhocExecution}, Scopes: install, Targets: []ResourceKind{KindInstall}},
		{ID: ActionRunLogsDelete, Domain: DomainActions, Title: "Delete action run logs", Description: "Delete logs and spans for runs that have ended, including copies in parent streams, and revoke the log writer.", Scopes: install, Targets: execution},
		{ID: RunbookRead, Domain: DomainActions, Title: "Read runbook definitions", Description: "Read app runbook definitions, steps, inputs and configuration.", Scopes: app, Targets: definition},
		{ID: RunbookCreate, Domain: DomainActions, Title: "Create runbook definitions", Description: "Create reusable runbook definitions in an app.", Scopes: app, Targets: []ResourceKind{KindApp}},
		{ID: RunbookUpdate, Domain: DomainActions, Title: "Update runbook definitions", Description: "Update runbook names, metadata and labels.", Scopes: app, Targets: definition},
		{ID: RunbookDelete, Domain: DomainActions, Title: "Delete runbook definitions", Description: "Delete app runbooks that are no longer referenced.", Scopes: app, Targets: definition},
		{ID: RunbookConfigWrite, Domain: DomainActions, Title: "Write runbook code", Description: "Author executable runbook steps and automatic triggers for an app.", Cautions: []OperationCaution{cautionConfigurationAuthoring}, Scopes: app, Targets: definition},
		{ID: InstallRunbookRead, Domain: DomainActions, Title: "Read install runbooks", Description: "Read installed runbooks, rendered configuration, runs and linked workflows.", Scopes: install, Targets: execution},
		{ID: NotebookRead, Domain: DomainActions, Title: "Read notebooks", Description: "Read notebooks, cell code, runs and environment variables. Reading run logs requires separate permission.", Scopes: install, Targets: execution},
		{ID: NotebookCreate, Domain: DomainActions, Title: "Create notebooks", Description: "Create an install notebook and start its environment.", Scopes: install, Targets: []ResourceKind{KindInstall}},
		{ID: NotebookUpdate, Domain: DomainActions, Title: "Update notebooks", Description: "Edit notebook metadata, author executable cells and reorder cells.", Scopes: install, Targets: execution},
		{ID: NotebookDelete, Domain: DomainActions, Title: "Delete notebooks", Description: "Delete install notebooks or their cells.", Scopes: install, Targets: execution},
		{ID: NotebookExecute, Domain: DomainActions, Title: "Run notebook cells", Description: "Run an existing notebook cell on its install. Editing cell code requires separate permission.", Scopes: install, Targets: []ResourceKind{KindInstall}},
	}
}

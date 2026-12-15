package permissions

const (
	ActionInspect         OperationID = "action.inspect"
	ActionCreate          OperationID = "action.create"
	ActionUpdate          OperationID = "action.update"
	ActionDelete          OperationID = "action.delete"
	ActionConfigCreate    OperationID = "action.config.create"
	InstallActionInspect  OperationID = "install.action.inspect"
	ActionAdhocExecute    OperationID = "action.adhoc.execute"
	ActionRunLogsDelete   OperationID = "action.run.logs.delete"
	RunbookInspect        OperationID = "runbook.inspect"
	RunbookCreate         OperationID = "runbook.create"
	RunbookUpdate         OperationID = "runbook.update"
	RunbookDelete         OperationID = "runbook.delete"
	RunbookConfigCreate   OperationID = "runbook.config.create"
	InstallRunbookInspect OperationID = "install.runbook.inspect"
	NotebookInspect       OperationID = "notebook.inspect"
	NotebookCreate        OperationID = "notebook.create"
	NotebookUpdate        OperationID = "notebook.update"
	NotebookDelete        OperationID = "notebook.delete"
	NotebookExecute       OperationID = "notebook.execute"
)

func ExecutionDefinitions() []OperationDefinition {
	app := []ResourceKind{KindOrg, KindApp}
	install := []ResourceKind{KindOrg, KindApp, KindInstall}
	definition := []ResourceKind{KindApp, KindOperation}
	execution := []ResourceKind{KindInstall, KindOperation}
	return []OperationDefinition{
		{ID: ActionInspect, Domain: DomainActions, Title: "Inspect action definitions", Description: "Read app action definitions, labels and executable configuration, including embedded records.", Scopes: app, Targets: definition},
		{ID: ActionCreate, Domain: DomainActions, Title: "Create action definitions", Description: "Create an action definition in an app.", Scopes: app, Targets: []ResourceKind{KindApp}},
		{ID: ActionUpdate, Domain: DomainActions, Title: "Update action definitions", Description: "Update action definition metadata and labels.", Scopes: app, Targets: definition},
		{ID: ActionDelete, Domain: DomainActions, Title: "Delete action definitions", Description: "Delete app action definitions and their existing cleanup effects.", Scopes: app, Targets: definition},
		{ID: ActionConfigCreate, Domain: DomainActions, Title: "Configure action code", Description: "Author executable action configuration and its automatic triggers for an app.", Cautions: []OperationCaution{cautionConfigurationAuthoring}, Scopes: app, Targets: definition},
		{ID: InstallActionInspect, Domain: DomainActions, Title: "Inspect install actions", Description: "Read installed actions, runs and steps with their existing embedded configuration, jobs and log metadata.", Scopes: install, Targets: execution},
		{ID: ActionAdhocExecute, Domain: DomainActions, Title: "Execute ad hoc actions", Description: "Submit action code for execution on an install.", Cautions: []OperationCaution{cautionAdhocExecution}, Scopes: install, Targets: []ResourceKind{KindInstall}},
		{ID: ActionRunLogsDelete, Domain: DomainActions, Title: "Delete action run logs", Description: "Delete terminal action-run logs, copied parent records and spans, and revoke the stream writer.", Scopes: install, Targets: execution},
		{ID: RunbookInspect, Domain: DomainActions, Title: "Inspect runbook definitions", Description: "Read app runbooks and their executable configuration, steps and inputs.", Scopes: app, Targets: definition},
		{ID: RunbookCreate, Domain: DomainActions, Title: "Create runbook definitions", Description: "Create an app runbook definition.", Scopes: app, Targets: []ResourceKind{KindApp}},
		{ID: RunbookUpdate, Domain: DomainActions, Title: "Update runbook definitions", Description: "Update app runbook metadata and labels.", Scopes: app, Targets: definition},
		{ID: RunbookDelete, Domain: DomainActions, Title: "Delete runbook definitions", Description: "Delete an app runbook subject to existing reference constraints.", Scopes: app, Targets: definition},
		{ID: RunbookConfigCreate, Domain: DomainActions, Title: "Configure runbook code", Description: "Author executable runbook steps and automatic triggers for an app.", Cautions: []OperationCaution{cautionConfigurationAuthoring}, Scopes: app, Targets: definition},
		{ID: InstallRunbookInspect, Domain: DomainActions, Title: "Inspect install runbooks", Description: "Read installed runbooks, rendered configuration and runs with their embedded workflows.", Scopes: install, Targets: execution},
		{ID: NotebookInspect, Domain: DomainActions, Title: "Inspect notebooks", Description: "Read install notebooks, executable cells and runs with their execution and log linkage.", Scopes: install, Targets: execution},
		{ID: NotebookCreate, Domain: DomainActions, Title: "Create notebooks", Description: "Create an install notebook and start its warm workflow.", Scopes: install, Targets: []ResourceKind{KindInstall}},
		{ID: NotebookUpdate, Domain: DomainActions, Title: "Update notebooks", Description: "Edit notebook metadata, author executable cells and reorder cells.", Scopes: install, Targets: execution},
		{ID: NotebookDelete, Domain: DomainActions, Title: "Delete notebooks", Description: "Delete install notebooks or their cells.", Scopes: install, Targets: execution},
		{ID: NotebookExecute, Domain: DomainActions, Title: "Execute notebook cells", Description: "Run an existing notebook cell on its install. Editing the code requires separate permission.", Cautions: []OperationCaution{cautionAdhocExecution}, Scopes: install, Targets: []ResourceKind{KindInstall}},
	}
}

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
		{ID: ActionInspect, Title: "Inspect action definitions", Description: "Read app action definitions, labels and executable configuration, including embedded records.", Scopes: app, Targets: definition},
		{ID: ActionCreate, Title: "Create action definitions", Description: "Create an action definition in an app.", Scopes: app, Targets: []ResourceKind{KindApp}},
		{ID: ActionUpdate, Title: "Update action definitions", Description: "Update action definition metadata and labels.", Scopes: app, Targets: definition},
		{ID: ActionDelete, Title: "Delete action definitions", Description: "Delete app action definitions and their existing cleanup effects.", Scopes: app, Targets: definition},
		{ID: ActionConfigCreate, Title: "Configure action code", Description: "Author executable action configuration and its automatic triggers for an app.", Scopes: app, Targets: definition},
		{ID: InstallActionInspect, Title: "Inspect install actions", Description: "Read installed actions, runs and steps with their existing embedded configuration, jobs and log metadata.", Scopes: install, Targets: execution},
		{ID: ActionAdhocExecute, Title: "Execute ad-hoc action", Description: "Submit arbitrary action code for execution on an install.", Scopes: install, Targets: []ResourceKind{KindInstall}},
		{ID: ActionRunLogsDelete, Title: "Delete action run logs", Description: "Delete terminal action-run logs, copied parent records and spans, and revoke the stream writer; legacy access requires org admin.", Scopes: install, Targets: execution},
		{ID: RunbookInspect, Title: "Inspect runbook definitions", Description: "Read app runbooks and their executable configuration, steps and inputs.", Scopes: app, Targets: definition},
		{ID: RunbookCreate, Title: "Create runbook definitions", Description: "Create an app runbook definition.", Scopes: app, Targets: []ResourceKind{KindApp}},
		{ID: RunbookUpdate, Title: "Update runbook definitions", Description: "Update app runbook metadata and labels.", Scopes: app, Targets: definition},
		{ID: RunbookDelete, Title: "Delete runbook definitions", Description: "Delete an app runbook subject to existing reference constraints.", Scopes: app, Targets: definition},
		{ID: RunbookConfigCreate, Title: "Configure runbook code", Description: "Author executable runbook steps and automatic triggers for an app.", Scopes: app, Targets: definition},
		{ID: InstallRunbookInspect, Title: "Inspect install runbooks", Description: "Read installed runbooks, rendered configuration and runs with their embedded workflows.", Scopes: install, Targets: execution},
		{ID: NotebookInspect, Title: "Inspect notebooks", Description: "Read install notebooks, executable cells and runs with their execution and log linkage.", Scopes: install, Targets: execution},
		{ID: NotebookCreate, Title: "Create notebooks", Description: "Create an install notebook and start its warm workflow.", Scopes: install, Targets: []ResourceKind{KindInstall}},
		{ID: NotebookUpdate, Title: "Update notebooks", Description: "Edit notebook metadata, author executable cells and reorder cells.", Scopes: install, Targets: execution},
		{ID: NotebookDelete, Title: "Delete notebooks", Description: "Delete install notebooks or their cells.", Scopes: install, Targets: execution},
		{ID: NotebookExecute, Title: "Execute notebook cells", Description: "Admit a cell execution on its owning install, including idempotent resubmission; accepted work continues under the existing execution contract.", Scopes: install, Targets: []ResourceKind{KindInstall}},
	}
}

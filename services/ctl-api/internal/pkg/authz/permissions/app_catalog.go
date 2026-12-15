package permissions

const (
	AppCreate             OperationID = "app.create"
	AppUpdate             OperationID = "app.update"
	AppAutomationManage   OperationID = "app.automation.manage"
	AppConfigRead         OperationID = "app.config.read"
	AppConfigWrite        OperationID = "app.config.write"
	AppConfigApply        OperationID = "app.config.apply"
	AppSecretsRead        OperationID = "app.secrets.read"
	AppSecretsWrite       OperationID = "app.secrets.write"
	AppBranchRead         OperationID = "app.branch.read"
	AppBranchWrite        OperationID = "app.branch.write"
	AppBranchDelete       OperationID = "app.branch.delete"
	AppBuildRead          OperationID = "app.build.read"
	AppBuildCreate        OperationID = "app.build.create"
	ComponentInspect      OperationID = "component.inspect"
	ComponentCreate       OperationID = "component.create"
	ComponentUpdate       OperationID = "component.update"
	ComponentDelete       OperationID = "component.delete"
	ComponentConfigRead   OperationID = "component.config.read"
	ComponentConfigWrite  OperationID = "component.config.write"
	AppComponentsBuild    OperationID = "app.components.build"
	ComponentBuildCreate  OperationID = "component.build.create"
	ComponentBuildInspect OperationID = "component_build.inspect"
	ComponentBuildCancel  OperationID = "component_build.cancel"
)

func AppDefinitions() []OperationDefinition {
	app := []ResourceKind{KindOrg, KindApp}
	component := []ResourceKind{KindOrg, KindApp, KindComponent}
	build := []ResourceKind{KindOrg, KindApp, KindComponentBuild}
	return []OperationDefinition{
		{ID: AppCreate, Domain: DomainApps, Title: "Create apps", Description: "Create an app in the organization.", Scopes: []ResourceKind{KindOrg}, Targets: []ResourceKind{KindOrg}},
		{ID: AppUpdate, Domain: DomainApps, Title: "Update app", Description: "Update app metadata and notification configuration.", Scopes: app, Targets: []ResourceKind{KindApp}},
		{ID: AppDelete, Domain: DomainApps, Title: "Delete apps", Description: "Delete apps and clean up their components and installs under the existing lifecycle constraints. Requires organization-wide authority.", Scopes: []ResourceKind{KindOrg}, Targets: []ResourceKind{KindApp}},
		{ID: AppAutomationManage, Domain: DomainApps, Title: "Manage app automation", Description: "Configuration activation, connected-repository authoring, builds, branch rollouts, install synchronization and event-driven execution. Authorizes automation's current and future targets within the scoped apps; accepted work retains existing execution semantics.", Scopes: app, Targets: []ResourceKind{KindApp, KindInstall, KindOperation, KindWorkflow}},
		{ID: AppConfigRead, Domain: DomainApps, Title: "Read app configuration", Description: "Read app configuration, source archives, graphs and configuration comparisons.", Scopes: app, Targets: []ResourceKind{KindApp}},
		{ID: AppConfigWrite, Domain: DomainApps, Title: "Write app configuration", Description: "Create app configuration. Applying it to installs requires additional permissions.", Cautions: []OperationCaution{cautionConfigurationAuthoring}, Scopes: app, Targets: []ResourceKind{KindApp}},
		{ID: AppConfigApply, Domain: DomainApps, Title: "Apply app configuration", Description: "Apply configuration to selected installs; each affected install also requires configuration update authority.", Scopes: app, Targets: []ResourceKind{KindApp}},
		{ID: AppSecretsRead, Domain: DomainApps, Title: "Read app secrets", Description: "Read the existing app secret listing response.", Scopes: app, Targets: []ResourceKind{KindApp}},
		{ID: AppSecretsWrite, Domain: DomainApps, Title: "Write app secrets", Description: "Create and delete app secrets.", Scopes: app, Targets: []ResourceKind{KindApp}},
		{ID: AppBranchRead, Domain: DomainApps, Title: "Read app branches", Description: "Read app branches, configuration, previews and run history including embedded install metadata.", Scopes: app, Targets: []ResourceKind{KindApp, KindOperation}},
		{ID: AppBranchWrite, Domain: DomainApps, Title: "Write app branch metadata", Description: "Create branches and update their metadata without dispatching branch runs.", Scopes: app, Targets: []ResourceKind{KindApp}},
		{ID: AppBranchDelete, Domain: DomainApps, Title: "Delete app branches", Description: "Delete app branches; deactivating each connected install additionally requires its configuration update authority.", Scopes: app, Targets: []ResourceKind{KindApp}},
		{ID: AppBuildRead, Domain: DomainApps, Title: "Read sandbox builds", Description: "Read app sandbox builds and their embedded metadata.", Scopes: app, Targets: []ResourceKind{KindApp}},
		{ID: AppBuildCreate, Domain: DomainApps, Title: "Create sandbox builds", Description: "Build an app sandbox artifact without applying it to installs.", Scopes: app, Targets: []ResourceKind{KindApp}},
		{ID: ComponentInspect, Domain: DomainApps, Title: "Inspect components", Description: "Read component responses including embedded dependencies, configuration and builds.", Scopes: component, Targets: []ResourceKind{KindComponent}},
		{ID: ComponentCreate, Domain: DomainApps, Title: "Create components", Description: "Create component definitions in an app.", Scopes: app, Targets: []ResourceKind{KindApp}},
		{ID: ComponentUpdate, Domain: DomainApps, Title: "Update components", Description: "Update component metadata and labels.", Scopes: component, Targets: []ResourceKind{KindComponent}},
		{ID: ComponentDelete, Domain: DomainApps, Title: "Delete components", Description: "Delete component definitions after existing active-config and install-use constraints permit cleanup.", Scopes: component, Targets: []ResourceKind{KindComponent}},
		{ID: ComponentConfigRead, Domain: DomainApps, Title: "Read component configuration", Description: "Read the component's current and historical configuration responses.", Scopes: component, Targets: []ResourceKind{KindComponent}},
		{ID: ComponentConfigWrite, Domain: DomainApps, Title: "Write component configuration", Description: "Create component configurations and update component type; automatically dispatched builds additionally require build creation authority.", Scopes: component, Targets: []ResourceKind{KindComponent}},
		{ID: AppComponentsBuild, Domain: DomainApps, Title: "Build all app components", Description: "Dispatch builds for the admitted app component set; each component additionally requires build creation authority.", Scopes: app, Targets: []ResourceKind{KindApp}},
		{ID: ComponentBuildCreate, Domain: DomainApps, Title: "Create component builds", Description: "Build a component artifact without applying it to installs.", Scopes: component, Targets: []ResourceKind{KindComponent}},
		{ID: ComponentBuildInspect, Domain: DomainApps, Title: "Inspect component builds", Description: "Read component build responses including embedded job metadata.", Scopes: build, Targets: []ResourceKind{KindComponentBuild}},
		{ID: ComponentBuildCancel, Domain: DomainApps, Title: "Cancel component builds", Description: "Cancel the queue signal of an existing component build.", Scopes: build, Targets: []ResourceKind{KindComponentBuild}},
	}
}

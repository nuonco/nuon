package permissions

const (
	AppCreate             OperationID = "app.create"
	AppUpdate             OperationID = "app.update"
	AppAutomationManage   OperationID = "app.automation.manage"
	AppConfigRead         OperationID = "app.config.read"
	AppConfigWrite        OperationID = "app.config.write"
	AppConfigApply        OperationID = "app.config.apply"
	AppSecretRead         OperationID = "app.secret.read"
	AppSecretManage       OperationID = "app.secret.manage"
	AppBranchRead         OperationID = "app.branch.read"
	AppBranchWrite        OperationID = "app.branch.write"
	AppBranchDelete       OperationID = "app.branch.delete"
	AppSandboxBuildRead   OperationID = "app.sandbox_build.read"
	AppSandboxBuildCreate OperationID = "app.sandbox_build.create"
	ComponentRead         OperationID = "component.read"
	ComponentCreate       OperationID = "component.create"
	ComponentUpdate       OperationID = "component.update"
	ComponentDelete       OperationID = "component.delete"
	ComponentConfigRead   OperationID = "component.config.read"
	ComponentConfigWrite  OperationID = "component.config.write"
	AppComponentBuildAll  OperationID = "app.component.build_all"
	ComponentBuildCreate  OperationID = "component.build.create"
	ComponentBuildRead    OperationID = "component.build.read"
	ComponentBuildCancel  OperationID = "component.build.cancel"
)

func AppDefinitions() []OperationDefinition {
	app := []ResourceKind{KindOrg, KindApp}
	component := []ResourceKind{KindOrg, KindApp, KindComponent}
	build := []ResourceKind{KindOrg, KindApp, KindComponentBuild}
	return []OperationDefinition{
		{ID: AppCreate, Domain: DomainApps, Title: "Create apps", Description: "Create new apps in the org.", Scopes: []ResourceKind{KindOrg}, Targets: []ResourceKind{KindOrg}},
		{ID: AppUpdate, Domain: DomainApps, Title: "Update apps", Description: "Update app settings, metadata and notification preferences.", Scopes: app, Targets: []ResourceKind{KindApp}},
		{ID: AppDelete, Domain: DomainApps, Title: "Delete apps", Description: "Delete apps and their components with org-wide access. Deprovision active installs first.", Scopes: []ResourceKind{KindOrg}, Targets: []ResourceKind{KindApp}},
		{ID: AppAutomationManage, Domain: DomainApps, Title: "Manage app automation", Description: "Sync and build app configurations, configure connected sources and run branch rollouts. Run install syncs and approve or deny creation of proposed installs.", Scopes: app, Targets: []ResourceKind{KindApp, KindInstall, KindOperation, KindWorkflow}},
		{ID: AppConfigRead, Domain: DomainApps, Title: "Read app configuration", Description: "Read app configurations, source archives, dependency graphs and config diffs.", Scopes: app, Targets: []ResourceKind{KindApp}},
		{ID: AppConfigWrite, Domain: DomainApps, Title: "Write app configuration", Description: "Create a configuration version. Applying it to installs requires separate access.", Cautions: []OperationCaution{cautionConfigurationAuthoring}, Scopes: app, Targets: []ResourceKind{KindApp}},
		{ID: AppConfigApply, Domain: DomainApps, Title: "Apply app configuration", Description: "Apply an app configuration to selected installs. Each affected install also requires configuration permission.", Scopes: app, Targets: []ResourceKind{KindApp}},
		{ID: AppSecretRead, Domain: DomainApps, Title: "Read app secret metadata", Description: "List secret names and lengths without seeing their values.", Scopes: app, Targets: []ResourceKind{KindApp}},
		{ID: AppSecretManage, Domain: DomainApps, Title: "Manage app secrets", Description: "Create and delete app secrets.", Scopes: app, Targets: []ResourceKind{KindApp}},
		{ID: AppBranchRead, Domain: DomainApps, Title: "Read app branches", Description: "Read app branches, branch configurations, previews and run history.", Scopes: app, Targets: []ResourceKind{KindApp, KindOperation}},
		{ID: AppBranchWrite, Domain: DomainApps, Title: "Write app branch metadata", Description: "Create branches and update their metadata without running branch rollouts.", Scopes: app, Targets: []ResourceKind{KindApp}},
		{ID: AppBranchDelete, Domain: DomainApps, Title: "Delete app branches", Description: "Delete app branches. Detaching connected installs also requires permission to configure each install.", Scopes: app, Targets: []ResourceKind{KindApp}},
		{ID: AppSandboxBuildRead, Domain: DomainApps, Title: "Read sandbox builds", Description: "Read app sandbox builds and their build metadata.", Scopes: app, Targets: []ResourceKind{KindApp}},
		{ID: AppSandboxBuildCreate, Domain: DomainApps, Title: "Create sandbox builds", Description: "Build an app sandbox artifact without applying it to installs.", Scopes: app, Targets: []ResourceKind{KindApp}},
		{ID: ComponentRead, Domain: DomainApps, Title: "Read components", Description: "Read app components, their dependencies, configurations and build summaries.", Scopes: component, Targets: []ResourceKind{KindComponent}},
		{ID: ComponentCreate, Domain: DomainApps, Title: "Create components", Description: "Create component definitions in an app.", Scopes: app, Targets: []ResourceKind{KindApp}},
		{ID: ComponentUpdate, Domain: DomainApps, Title: "Update components", Description: "Update component names, metadata and labels.", Scopes: component, Targets: []ResourceKind{KindComponent}},
		{ID: ComponentDelete, Domain: DomainApps, Title: "Delete components", Description: "Delete component definitions once they are no longer referenced by active configs or installs.", Scopes: component, Targets: []ResourceKind{KindComponent}},
		{ID: ComponentConfigRead, Domain: DomainApps, Title: "Read component configuration", Description: "Read current and historical component configurations.", Scopes: component, Targets: []ResourceKind{KindComponent}},
		{ID: ComponentConfigWrite, Domain: DomainApps, Title: "Write component configuration", Description: "Create component configurations and change component type. Triggering automatic builds also requires build creation permission.", Scopes: component, Targets: []ResourceKind{KindComponent}},
		{ID: AppComponentBuildAll, Domain: DomainApps, Title: "Build all app components", Description: "Start builds for all eligible components in an app. You also need permission to create builds for each component.", Scopes: app, Targets: []ResourceKind{KindApp}},
		{ID: ComponentBuildCreate, Domain: DomainApps, Title: "Create component builds", Description: "Build a component artifact without deploying it to installs.", Scopes: component, Targets: []ResourceKind{KindComponent}},
		{ID: ComponentBuildRead, Domain: DomainApps, Title: "Read component builds", Description: "Read component builds, their status and linked runner jobs.", Scopes: build, Targets: []ResourceKind{KindComponentBuild}},
		{ID: ComponentBuildCancel, Domain: DomainApps, Title: "Cancel component builds", Description: "Cancel an in-progress component build.", Scopes: build, Targets: []ResourceKind{KindComponentBuild}},
	}
}

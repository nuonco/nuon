package permissions

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
)

type OperationID string
type BundleID string
type PermissionRef string

func (id OperationID) Ref() PermissionRef { return PermissionRef(id) }
func (id BundleID) Ref() PermissionRef    { return PermissionRef(id) }

const (
	AppDelete              OperationID = "app.delete"
	InstallAdminister      OperationID = "install.administer"
	LogStreamRead          OperationID = "log_stream.read"
	RunnerJobClaim         OperationID = "runner_job.claim"
	StackReport            OperationID = "stack.report"
	OrgReadOp              OperationID = "org.read"
	AppReadOp              OperationID = "app.read"
	InstallReadOp          OperationID = "install.read"
	InstallCreate          OperationID = "install.create"
	InstallConfigure       OperationID = "install.configure"
	InstallExecute         OperationID = "install.execute"
	RunnerJobReadOp        OperationID = "runner_job.read"
	RunnerJobCancel        OperationID = "runner_job.cancel"
	LogStreamAppend        OperationID = "log_stream.append"
	WorkflowRead           OperationID = "workflow.read"
	InstallStateRead       OperationID = "install.state.read"
	InstallConfigRead      OperationID = "install.config.read"
	InstallHistoryRead     OperationID = "install.history.read"
	InstallRunnerBootstrap OperationID = "install.runner.bootstrap"
	InstallCollectorManage OperationID = "install.collector.manage"
	PolicyReportRead       OperationID = "policy_report.read"
	PolicyAnalyticsRead    OperationID = "policy_analytics.read"
	AppBundleRead          OperationID = "app.bundle.read"
	AppBundleCreate        OperationID = "app.bundle.create"
	MarketplaceSignup      OperationID = "app.marketplace.signup"
	AppBundleDownload      OperationID = "app.bundle.download"
	QueueRead              OperationID = "queue.read"
	QueueGraphRead         OperationID = "queue.graph.read"
)

type OperationDomain string

const (
	DomainApps           OperationDomain = "apps"
	DomainInstalls       OperationDomain = "installs"
	DomainRunners        OperationDomain = "runners"
	DomainActions        OperationDomain = "actions"
	DomainInfrastructure OperationDomain = "infrastructure"
	DomainTriggers       OperationDomain = "triggers"
	DomainIntegrations   OperationDomain = "integrations"
	DomainAccess         OperationDomain = "access"
	DomainObservability  OperationDomain = "observability"
	DomainOrganization   OperationDomain = "organization"
)

// OperationDefinition describes an atomic capability checked during authorization.
type OperationDefinition struct {
	ID          OperationID        `json:"id"`
	Domain      OperationDomain    `json:"domain"`
	Title       string             `json:"title"`
	Description string             `json:"description"`
	Cautions    []OperationCaution `json:"cautions,omitempty"`
	// Scopes lists the resource kinds at which this permission can be bound.
	Scopes []ResourceKind `json:"scopes"`
	// Targets lists the resource kinds this operation acts on.
	Targets []ResourceKind `json:"targets,omitempty"`
}

type OperationCaution struct {
	Code        string `json:"code"`
	Description string `json:"description"`
}

// BundleDefinition groups operations and nested bundles into a named permission set.
type BundleDefinition struct {
	ID          BundleID `json:"id"`
	Title       string   `json:"title"`
	Description string   `json:"description"`
	// Every member must support every advertised binding scope.
	Scopes  []ResourceKind  `json:"scopes"`
	Members []PermissionRef `json:"members"`
}

type Catalog struct {
	operations map[OperationID]OperationDefinition
	bundles    map[BundleID]BundleDefinition
	expanded   map[PermissionRef][]OperationID
	revision   string
}

var defaultCatalog = sync.OnceValues(buildDefaultCatalog)

func DefaultCatalog() (*Catalog, error) {
	return defaultCatalog()
}

func buildDefaultCatalog() (*Catalog, error) {
	// Writing permission entries:
	//
	//   - Choose the domain where users would look for the permission.
	//   - Use domains only for navigation. They don't define scopes, targets or bundles.
	//   - Start titles with a verb, name the resource and use sentence case.
	//   - Describe the effect in one short sentence using product terms.
	//   - Mention surprising limits or extra permissions, such as needing
	//     separate permission to apply a configuration after writing it.
	//   - Leave out route and storage details.
	org := []ResourceKind{KindOrg}
	app := []ResourceKind{KindOrg, KindApp}
	install := []ResourceKind{KindOrg, KindApp, KindInstall}
	job := []ResourceKind{KindOrg, KindApp, KindInstall, KindRunnerJob}
	stream := []ResourceKind{KindOrg, KindApp, KindInstall, KindRunnerJob, KindLogStream}
	definitions := []OperationDefinition{
		{ID: OrgReadOp, Domain: DomainOrganization, Title: "Read org", Description: "Read basic org details and metadata. App and install bindings also grant this for their org.", Scopes: install, Targets: []ResourceKind{KindOrg}},
		{ID: AppReadOp, Domain: DomainApps, Title: "Read apps", Description: "Read app details, status and configuration summaries.", Scopes: app, Targets: []ResourceKind{KindApp}},
		{ID: InstallReadOp, Domain: DomainInstalls, Title: "Read installs", Description: "Read install details, status, linked app metadata and current state summaries.", Scopes: install, Targets: []ResourceKind{KindInstall}},
		{ID: InstallConfigure, Domain: DomainInstalls, Title: "Configure installs", Description: "Update install settings, inputs, selected app configuration and secret sync, including the workflows those changes trigger.", Scopes: install, Targets: []ResourceKind{KindInstall}},
		{ID: InstallExecute, Domain: DomainInstalls, Title: "Run install operations", Description: "Provision, deploy, recover and tear down infrastructure, run configured actions and runbooks, and control workflows. Continuing a workflow may require the original action's permissions.", Cautions: []OperationCaution{cautionInfrastructureTeardown}, Scopes: install, Targets: []ResourceKind{KindInstall, KindWorkflow}},
		{ID: InstallAdminister, Domain: DomainInstalls, Title: "Delete or forget install records", Description: "Forget installs or installed components in the control plane. Deleting an install also requires permission to run install operations.", Cautions: []OperationCaution{cautionInstallRecordDeletion}, Scopes: install, Targets: []ResourceKind{KindInstall}},
		{ID: InstallStateRead, Domain: DomainInstalls, Title: "Read install state", Description: "Read current and historical install state with sensitive inputs redacted, plus component outputs, resource status and drift.", Scopes: install, Targets: []ResourceKind{KindInstall}},
		{ID: InstallConfigRead, Domain: DomainInstalls, Title: "Read install configuration", Description: "Read install inputs, rendered readme, cloud roles, stack outputs and CLI config with standard redaction. Reading orphaned records requires org-wide access.", Scopes: install, Targets: []ResourceKind{KindInstall, KindOperation}},
		{ID: InstallHistoryRead, Domain: DomainInstalls, Title: "Read install history", Description: "Read deploys, sandbox and stack runs, events and linked records. Reading orphaned records requires org-wide access.", Scopes: install, Targets: []ResourceKind{KindInstall, KindOperation}},
		{ID: InstallCreate, Domain: DomainInstalls, Title: "Create installs", Description: "Create and provision installs for an app, including their initial managed identities.", Scopes: app, Targets: []ResourceKind{KindApp}},
		{ID: InstallRunnerBootstrap, Domain: DomainRunners, Title: "Bootstrap install runners", Description: "Issue a bootstrap credential for an install's runner.", Scopes: install, Targets: []ResourceKind{KindInstall}},
		{ID: InstallCollectorManage, Domain: DomainObservability, Title: "Manage install collectors", Description: "Create or revoke an install's managed telemetry collector identity and access.", Scopes: install, Targets: []ResourceKind{KindInstall}},
		{ID: WorkflowRead, Domain: DomainInstalls, Title: "Read workflows", Description: "Read workflows, steps, approvals and execution plan summaries.", Scopes: install, Targets: []ResourceKind{KindWorkflow}},
		{ID: RunnerJobReadOp, Domain: DomainRunners, Title: "Read runner jobs", Description: "Read runner jobs, status and redacted execution plans.", Scopes: append(slices.Clone(job), KindRunner), Targets: []ResourceKind{KindRunnerJob}},
		{ID: RunnerJobCancel, Domain: DomainRunners, Title: "Cancel runner jobs", Description: "Cancel an active runner job when its state allows cancellation.", Scopes: job, Targets: []ResourceKind{KindRunnerJob}},
		{ID: LogStreamRead, Domain: DomainObservability, Title: "Read log streams", Description: "Read logs and spans from a stream, including entries copied from related streams.", Scopes: stream, Targets: []ResourceKind{KindLogStream}},
		{ID: LogStreamAppend, Domain: DomainObservability, Title: "Write logs", Description: "Append records to a log stream. Records may also appear in its parent stream.", Scopes: []ResourceKind{KindOrg, KindApp, KindInstall, KindLogStream, KindRunner}, Targets: []ResourceKind{KindLogStream}},
		{ID: PolicyReportRead, Domain: DomainObservability, Title: "Read policy reports", Description: "Read and export policy validation reports for builds, deploys and sandbox runs.", Scopes: install, Targets: []ResourceKind{KindOperation}},
		{ID: PolicyAnalyticsRead, Domain: DomainObservability, Title: "Read policy analytics", Description: "Read aggregate policy results across an app and its installs. Not available at install scope.", Scopes: app, Targets: []ResourceKind{KindApp}},
		{ID: AppBundleRead, Domain: DomainApps, Title: "Read app bundle metadata", Description: "Read publish status and version metadata for app bundles without downloading archives.", Scopes: app, Targets: []ResourceKind{KindApp}},
		{ID: MarketplaceSignup, Domain: DomainInstalls, Title: "Sign up AWS Marketplace buyers", Description: "Verify an AWS Marketplace buyer's registration token, create the install for their agreement and launch it. Only buyers with an active agreement for the app's product get an install.", Scopes: app, Targets: []ResourceKind{KindApp}},
		{ID: AppBundleCreate, Domain: DomainApps, Title: "Create app bundles", Description: "Publish a bundle archive from an app's pinned configuration and build artifacts.", Scopes: app, Targets: []ResourceKind{KindApp}},
		{ID: AppBundleDownload, Domain: DomainApps, Title: "Download app bundles", Description: "Generate a time-limited download URL for an app bundle archive.", Scopes: app, Targets: []ResourceKind{KindApp}},
		{ID: QueueRead, Domain: DomainInstalls, Title: "Read queues", Description: "Read execution queues, status and queued signals for scoped resources.", Scopes: install, Targets: []ResourceKind{KindOperation}},
		{ID: QueueGraphRead, Domain: DomainObservability, Title: "Read queue execution graphs", Description: "Follow related signals across queues in the org.", Scopes: org, Targets: []ResourceKind{KindOrg}},
	}
	definitions = append(definitions, OrgDefinitions()...)
	definitions = append(definitions, AppDefinitions()...)
	definitions = append(definitions, ExecutionDefinitions()...)
	definitions = append(definitions, IntegrationDefinitions()...)
	definitions = append(definitions, RunnerDefinitions()...)
	definitions = append(definitions, RunnerProtocolDefinitions()...)
	definitions = append(definitions, WorkloadDefinitions()...)
	definitions = append(definitions, AccessDefinitions()...)
	definitions = append(definitions, TriggerDefinitions()...)
	for _, op := range definitions {
		switch op.Domain {
		case DomainApps, DomainInstalls, DomainRunners, DomainActions, DomainInfrastructure,
			DomainTriggers, DomainIntegrations, DomainAccess, DomainObservability, DomainOrganization:
		default:
			return nil, fmt.Errorf("operation %q has unknown domain %q", op.ID, op.Domain)
		}
	}
	return NewCatalog(definitions, BundleDefinitions())
}

func NewCatalog(operations []OperationDefinition, bundles []BundleDefinition) (*Catalog, error) {
	c := &Catalog{
		operations: make(map[OperationID]OperationDefinition, len(operations)),
		bundles:    make(map[BundleID]BundleDefinition, len(bundles)),
		expanded:   make(map[PermissionRef][]OperationID, len(operations)+len(bundles)),
	}
	cautions := make(map[string]string)
	for _, definition := range operations {
		if !validOperationID(definition.ID) || definition.Title == "" || definition.Description == "" {
			return nil, fmt.Errorf("operation definition requires a stable ID, title and description")
		}
		if _, exists := c.operations[definition.ID]; exists {
			return nil, fmt.Errorf("duplicate operation definition %q", definition.ID)
		}
		if len(definition.Scopes) == 0 || len(definition.Targets) == 0 {
			return nil, fmt.Errorf("operation %q requires scopes and targets", definition.ID)
		}
		for _, kind := range append(slices.Clone(definition.Scopes), definition.Targets...) {
			if err := kind.Validate(); err != nil {
				return nil, fmt.Errorf("permission %q: %w", definition.ID, err)
			}
		}
		for _, scope := range definition.Scopes {
			for _, target := range definition.Targets {
				if !scopeSupports(scope, target, definition.ID) {
					return nil, fmt.Errorf("permission %q has no matcher from %q to %q", definition.ID, scope, target)
				}
			}
		}
		for _, caution := range definition.Cautions {
			if strings.TrimSpace(caution.Code) == "" || strings.TrimSpace(caution.Description) == "" {
				return nil, fmt.Errorf("operation %q requires a caution code and description", definition.ID)
			}
			if previous, ok := cautions[caution.Code]; ok && previous != caution.Description {
				return nil, fmt.Errorf("operation %q has conflicting description for caution %q", definition.ID, caution.Code)
			}
			cautions[caution.Code] = caution.Description
		}
		definition.Scopes = sortedUnique(definition.Scopes)
		definition.Targets = sortedUnique(definition.Targets)
		definition.Cautions = slices.Clone(definition.Cautions)
		c.operations[definition.ID] = definition
		c.expanded[definition.ID.Ref()] = []OperationID{definition.ID}
	}
	for _, definition := range bundles {
		kind, name, found := strings.Cut(string(definition.ID), ":")
		if !found || !validScopeID(kind) || !validScopeID(name) || definition.Title == "" || definition.Description == "" {
			return nil, fmt.Errorf("bundle definition requires a kind:name ID, title and description")
		}
		if _, exists := c.bundles[definition.ID]; exists {
			return nil, fmt.Errorf("duplicate bundle definition %q", definition.ID)
		}
		if len(definition.Scopes) == 0 || len(definition.Members) == 0 {
			return nil, fmt.Errorf("bundle %q requires scopes and members", definition.ID)
		}
		for _, kind := range definition.Scopes {
			if err := kind.Validate(); err != nil {
				return nil, err
			}
		}
		definition.Scopes = sortedUnique(definition.Scopes)
		definition.Members = sortedUnique(definition.Members)
		c.bundles[definition.ID] = definition
	}
	for id := range c.bundles {
		if _, err := c.expand(id.Ref(), make(map[PermissionRef]bool)); err != nil {
			return nil, err
		}
	}
	data, err := json.Marshal(struct {
		Operations []OperationDefinition
		Bundles    []BundleDefinition
	}{c.Operations(), c.Bundles()})
	if err != nil {
		return nil, err
	}
	hash := sha256.Sum256(data)
	c.revision = hex.EncodeToString(hash[:])
	return c, nil
}

func (c *Catalog) expand(id PermissionRef, visiting map[PermissionRef]bool) ([]OperationID, error) {
	if expanded, ok := c.expanded[id]; ok {
		return expanded, nil
	}
	definition, ok := c.bundles[BundleID(id)]
	if !ok {
		return nil, fmt.Errorf("unknown permission reference %q", id)
	}
	if visiting[id] {
		return nil, fmt.Errorf("permission bundle cycle at %q", id)
	}
	visiting[id] = true
	var operations []OperationID
	for _, member := range definition.Members {
		leaves, err := c.expand(member, visiting)
		if err != nil {
			return nil, err
		}
		for _, scope := range definition.Scopes {
			if !slices.Contains(c.referenceScopes(member), scope) {
				return nil, fmt.Errorf("bundle %q at %q scope cannot include %q", id, scope, member)
			}
		}
		operations = append(operations, leaves...)
	}
	delete(visiting, id)
	c.expanded[id] = sortedUnique(operations)
	return c.expanded[id], nil
}

func (c *Catalog) Revision() string {
	return c.revision
}

func (c *Catalog) Operations() []OperationDefinition {
	definitions := make([]OperationDefinition, 0, len(c.operations))
	for _, definition := range c.operations {
		definition.Scopes = slices.Clone(definition.Scopes)
		definition.Targets = slices.Clone(definition.Targets)
		definition.Cautions = slices.Clone(definition.Cautions)
		definitions = append(definitions, definition)
	}
	slices.SortFunc(definitions, func(a, b OperationDefinition) int {
		return cmp.Compare(a.ID, b.ID)
	})
	return definitions
}

func (c *Catalog) Bundles() []BundleDefinition {
	definitions := make([]BundleDefinition, 0, len(c.bundles))
	for _, definition := range c.bundles {
		definition.Scopes = slices.Clone(definition.Scopes)
		definition.Members = slices.Clone(definition.Members)
		definitions = append(definitions, definition)
	}
	slices.SortFunc(definitions, func(a, b BundleDefinition) int { return cmp.Compare(a.ID, b.ID) })
	return definitions
}

func (c *Catalog) referenceScopes(ref PermissionRef) []ResourceKind {
	if operation, ok := c.operations[OperationID(ref)]; ok {
		return operation.Scopes
	}
	return c.bundles[BundleID(ref)].Scopes
}

func (c *Catalog) ValidateReferences(kind ResourceKind, references ...PermissionRef) error {
	if err := kind.Validate(); err != nil {
		return err
	}
	if len(references) == 0 {
		return fmt.Errorf("at least one permission reference is required")
	}
	for _, ref := range references {
		if !slices.Contains(c.referenceScopes(ref), kind) {
			return fmt.Errorf("unsupported permission %q at %q scope", ref, kind)
		}
	}
	return nil
}

func (c *Catalog) Expand(references ...PermissionRef) ([]OperationID, error) {
	var operations []OperationID
	for _, ref := range references {
		expanded, ok := c.expanded[ref]
		if !ok {
			return nil, fmt.Errorf("unknown permission reference %q", ref)
		}
		operations = append(operations, expanded...)
	}
	return sortedUnique(operations), nil
}

func validOperationID(id OperationID) bool {
	parts := strings.Split(string(id), ".")
	if len(parts) < 2 {
		return false
	}
	for _, part := range parts {
		if !validScopeID(part) {
			return false
		}
	}
	return true
}

func sortedUnique[T ~string](values []T) []T {
	values = slices.Clone(values)
	slices.Sort(values)
	return slices.Compact(values)
}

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
	OrgInspect             OperationID = "org.inspect"
	AppInspect             OperationID = "app.inspect"
	InstallInspect         OperationID = "install.inspect"
	InstallCreate          OperationID = "install.create"
	InstallConfigure       OperationID = "install.configure"
	InstallExecute         OperationID = "install.execute"
	RunnerJobInspect       OperationID = "runner_job.inspect"
	RunnerJobCancel        OperationID = "runner_job.cancel"
	LogStreamAppend        OperationID = "log_stream.append"
	WorkflowInspect        OperationID = "workflow.inspect"
	InstallStateRead       OperationID = "install.state.read"
	InstallConfigRead      OperationID = "install.config.read"
	InstallHistoryRead     OperationID = "install.history.read"
	InstallRunnerBootstrap OperationID = "install.runner.bootstrap"
	InstallCollectorManage OperationID = "install.collector.manage"
	PolicyReportInspect    OperationID = "policy_report.inspect"
	PolicyAnalyticsRead    OperationID = "policy_analytics.read"
	AppBundleRead          OperationID = "app.bundle.read"
	AppBundleCreate        OperationID = "app.bundle.create"
	AppBundleDownload      OperationID = "app.bundle.download"
	QueueInspect           OperationID = "queue.inspect"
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
		{ID: OrgInspect, Domain: DomainOrganization, Title: "Inspect org", Description: "Read the org inspection response. App and install bindings also grant it for their org.", Scopes: install, Targets: []ResourceKind{KindOrg}},
		{ID: AppInspect, Domain: DomainApps, Title: "Inspect app", Description: "Read the app inspection response.", Scopes: app, Targets: []ResourceKind{KindApp}},
		{ID: InstallInspect, Domain: DomainInstalls, Title: "Inspect install", Description: "Read the install inspection response, including embedded metadata.", Scopes: install, Targets: []ResourceKind{KindInstall}},
		{ID: InstallConfigure, Domain: DomainInstalls, Title: "Configure install", Description: "Update install settings, inputs, selected app configuration and secret synchronization, including the resulting configured workflows.", Scopes: install, Targets: []ResourceKind{KindInstall}},
		{ID: InstallExecute, Domain: DomainInstalls, Title: "Execute and control install operations", Description: "Provision, deploy, recover, reconcile drift, deprovision, and run configured actions and runbooks. Approve, retry, skip or cancel workflows. Continuing a workflow may also require permission to configure the install, run ad hoc code or manage app automation. Cancellation remains available without executable targets.", Cautions: []OperationCaution{cautionInfrastructureTeardown}, Scopes: install, Targets: []ResourceKind{KindInstall, KindWorkflow}},
		{ID: InstallAdminister, Domain: DomainInstalls, Title: "Administer install records", Description: "Delete or forget install and component records and perform administrative cleanup. Tearing down infrastructure requires install execution permission.", Cautions: []OperationCaution{cautionInstallRecordDeletion}, Scopes: install, Targets: []ResourceKind{KindInstall}},
		{ID: InstallStateRead, Domain: DomainInstalls, Title: "Read install state", Description: "Read current and historical install state, resource status and drift, with existing redaction.", Scopes: install, Targets: []ResourceKind{KindInstall}},
		{ID: InstallConfigRead, Domain: DomainInstalls, Title: "Read install configuration", Description: "Read install inputs, rendered readme, cloud roles, stack outputs and CLI configuration with existing redaction. Retained standalone records without live ancestry require org-wide authority.", Scopes: install, Targets: []ResourceKind{KindInstall, KindOperation}},
		{ID: InstallHistoryRead, Domain: DomainInstalls, Title: "Read install history", Description: "Read deploys, sandbox and stack runs, events and their existing embedded records. Retained standalone records without live ancestry require org-wide authority.", Scopes: install, Targets: []ResourceKind{KindInstall, KindOperation}},
		{ID: InstallCreate, Domain: DomainInstalls, Title: "Create installs", Description: "Create and provision installs for an app, including its initial managed identities.", Scopes: app, Targets: []ResourceKind{KindApp}},
		{ID: InstallRunnerBootstrap, Domain: DomainRunners, Title: "Bootstrap install runner", Description: "Issue a bootstrap credential for the install's runner.", Scopes: install, Targets: []ResourceKind{KindInstall}},
		{ID: InstallCollectorManage, Domain: DomainObservability, Title: "Manage install collector", Description: "Create or revoke the install's managed telemetry collector identity and grants.", Scopes: install, Targets: []ResourceKind{KindInstall}},
		{ID: WorkflowInspect, Domain: DomainInstalls, Title: "Inspect workflow", Description: "Read workflows and their steps, approvals and plan contents.", Scopes: install, Targets: []ResourceKind{KindWorkflow}},
		{ID: RunnerJobInspect, Domain: DomainRunners, Title: "Inspect job", Description: "Read the job inspection response, including assigned jobs on the runner protocol.", Scopes: append(slices.Clone(job), KindRunner), Targets: []ResourceKind{KindRunnerJob}},
		{ID: RunnerJobCancel, Domain: DomainRunners, Title: "Cancel job", Description: "Cancel an existing job, subject to its state constraints.", Scopes: job, Targets: []ResourceKind{KindRunnerJob}},
		{ID: LogStreamRead, Domain: DomainObservability, Title: "Read log stream", Description: "Read the whole stream, including shared or copied records.", Scopes: stream, Targets: []ResourceKind{KindLogStream}},
		{ID: LogStreamAppend, Domain: DomainObservability, Title: "Append log stream", Description: "Append records with the existing parent-copy side effects.", Scopes: []ResourceKind{KindOrg, KindApp, KindInstall, KindLogStream, KindRunner}, Targets: []ResourceKind{KindLogStream}},
		{ID: PolicyReportInspect, Domain: DomainObservability, Title: "Inspect policy reports", Description: "Read and export reports for verified build, deploy and sandbox-run owners.", Scopes: install, Targets: []ResourceKind{KindOperation}},
		{ID: PolicyAnalyticsRead, Domain: DomainObservability, Title: "Read policy analytics", Description: "Read aggregate policy results across an app, including its installs; not available at install scope.", Scopes: app, Targets: []ResourceKind{KindApp}},
		{ID: AppBundleRead, Domain: DomainApps, Title: "Read app bundle metadata", Description: "Read publish status and metadata for app bundles.", Scopes: app, Targets: []ResourceKind{KindApp}},
		{ID: AppBundleCreate, Domain: DomainApps, Title: "Create app bundles", Description: "Publish an archive from an app's pinned configuration and build artifacts.", Scopes: app, Targets: []ResourceKind{KindApp}},
		{ID: AppBundleDownload, Domain: DomainApps, Title: "Download app bundles", Description: "Issue a presigned download URL for an app archive; issued URLs retain their existing expiry behavior.", Scopes: app, Targets: []ResourceKind{KindApp}},
		{ID: QueueInspect, Domain: DomainInstalls, Title: "Inspect queues", Description: "Read queues, status and signals under their verified owner, including existing embedded signal payloads.", Scopes: install, Targets: []ResourceKind{KindOperation}},
		{ID: QueueGraphRead, Domain: DomainObservability, Title: "Read execution graphs", Description: "Read recursive execution graphs that can cross queue ownership boundaries within the org.", Scopes: org, Targets: []ResourceKind{KindOrg}},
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

func (c *Catalog) OperationTitle(id OperationID) string {
	return c.operations[id].Title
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

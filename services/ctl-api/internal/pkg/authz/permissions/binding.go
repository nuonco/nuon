package permissions

import (
	"fmt"
	"slices"
)

const KindWorkflow ResourceKind = "workflow"

func (kind ResourceKind) Validate() error {
	switch kind {
	case KindOrg, KindApp, KindInstall, KindComponent, KindComponentBuild, KindComponentConfig,
		KindStack, KindTelemetry, KindPhoneHome, KindRunnerJob, KindRunner, KindLogStream,
		KindExecutionState, KindEvent, KindNotification, KindOperation, KindWorkflow:
		return nil
	default:
		return fmt.Errorf("invalid resource kind %q", kind)
	}
}

// BindingScope selects one resource, or every resource of one kind within the
// binding's org. The same scope applies to every permission in the binding.
type BindingScope struct {
	Kind ResourceKind `json:"kind"`
	ID   string       `json:"id"`
}

// CompiledGrant keeps an expanded permission set paired with its org and scope.
// A catalog revision change invalidates the grant; callers must compile it again.
type CompiledGrant struct {
	orgID      string
	revision   string
	scope      BindingScope
	operations []OperationID
}

// Compile expands permission references into a grant at the given scope, checking
// scope compatibility. The caller supplies a trusted org and resource ownership.
func (c *Catalog) Compile(orgID string, scope BindingScope, references ...PermissionRef) (*CompiledGrant, error) {
	if !validScopeID(orgID) {
		return nil, fmt.Errorf("binding requires an explicit trusted org ID")
	}
	if scope.ID != "*" && !validScopeID(scope.ID) {
		return nil, fmt.Errorf("binding requires a resource ID or wildcard")
	}
	if scope.Kind == KindOrg && scope.ID != "*" && scope.ID != orgID {
		return nil, fmt.Errorf("org scope must select the trusted org")
	}
	if err := c.ValidateReferences(scope.Kind, references...); err != nil {
		return nil, err
	}
	operations, err := c.Expand(references...)
	if err != nil {
		return nil, err
	}
	return &CompiledGrant{orgID: orgID, revision: c.revision, scope: scope, operations: operations}, nil
}

func (g *CompiledGrant) Operations() []OperationID {
	return slices.Clone(g.operations)
}

// QueryScopes selects the binding scopes that grant an operation in an org.
// Collection queries use these scopes and resource ownership to filter rows
// before counting or paginating.
func (c *Catalog) QueryScopes(operation OperationID, kind ResourceKind, orgID string, grants []*CompiledGrant) ([]BindingScope, error) {
	if !validScopeID(orgID) {
		return nil, fmt.Errorf("permission query requires a trusted org ID")
	}
	definition, ok := c.operations[operation]
	if !ok || !slices.Contains(definition.Targets, kind) {
		return nil, fmt.Errorf("unsupported query operation %q for %q", operation, kind)
	}
	result := make([]BindingScope, 0)
	for _, grant := range grants {
		if grant == nil || grant.revision != c.revision {
			return nil, fmt.Errorf("permissions require grants compiled with the current catalog")
		}
		if grant.orgID == orgID && slices.Contains(grant.operations, operation) {
			result = append(result, grant.scope)
		}
	}
	return result, nil
}

package authz

import (
	"context"
	"fmt"
	"slices"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
)

func (c *Client) RequireOrgOperation(ctx context.Context, orgID string, operation permissions.OperationID) error {
	return c.RequireAnyOrgOperation(ctx, orgID, operation)
}

// RequireAnyOrgOperation authorizes org-level management when the caller has
// at least one listed capability scoped to the org.
func (c *Client) RequireAnyOrgOperation(ctx context.Context, orgID string, operations ...permissions.OperationID) error {
	contextOrg, err := cctx.OrgIDFromContext(ctx)
	if err != nil || contextOrg != orgID {
		return stderr.ErrAuthorization{Err: fmt.Errorf("organization context does not match"), Description: "organization access denied"}
	}
	accountID, err := cctx.AccountIDFromContext(ctx)
	if err != nil || accountID == "" {
		return stderr.ErrAuthorization{Err: fmt.Errorf("account context is required"), Description: "organization access denied"}
	}
	grants, err := c.LoadBindingGrants(ctx, orgID, accountID)
	if err != nil {
		return err
	}
	catalog, err := permissions.DefaultCatalog()
	if err != nil {
		return err
	}
	for _, operation := range operations {
		if catalog.Match(permissions.Check{Operation: operation, Grants: grants,
			Target: permissions.Target{ResolvedTarget: permissions.ResolvedTarget{Scope: permissions.Scope{Kind: permissions.KindOrg, OrgID: orgID, ID: orgID}}}}).Matched {
			return nil
		}
	}
	return stderr.ErrAuthorization{Err: fmt.Errorf("operations %v are not authorized", operations), Description: "organization access denied"}
}

// RequireOrgRoleGrant verifies that the caller has org-wide authority for every
// operation in the role. Callers also authorize the management operation and
// hold the relevant locks through both checks and the mutation.
func (c *Client) RequireOrgRoleGrant(ctx context.Context, orgID, roleID string) error {
	contextOrg, err := cctx.OrgIDFromContext(ctx)
	if err != nil || contextOrg != orgID {
		return stderr.ErrAuthorization{Err: fmt.Errorf("organization context does not match"), Description: "organization access denied"}
	}
	accountID, err := cctx.AccountIDFromContext(ctx)
	if err != nil || accountID == "" {
		return stderr.ErrAuthorization{Err: fmt.Errorf("account context is required"), Description: "organization access denied"}
	}
	grants, err := c.LoadBindingGrants(ctx, orgID, accountID)
	if err != nil {
		return err
	}
	var definition app.RoleDefinition
	if err := c.db.WithContext(ctx).Where(app.RoleDefinition{ID: roleID, OrgID: orgID}).Take(&definition).Error; err != nil {
		return err
	}
	catalog, err := permissions.DefaultCatalog()
	if err != nil {
		return err
	}
	candidate, err := definition.Definition().Compile(catalog, orgID, permissions.BindingScope{Kind: permissions.KindOrg, ID: orgID})
	if err != nil {
		return err
	}
	operations := candidate.Operations()
	for _, operation := range catalog.Operations() {
		if !slices.Contains(operations, operation.ID) {
			continue
		}
		scopes, err := catalog.QueryScopes(operation.ID, operation.Targets[0], orgID, grants)
		if err != nil {
			return err
		}
		if !slices.ContainsFunc(scopes, func(scope permissions.BindingScope) bool {
			return scope.Kind == permissions.KindOrg && (scope.ID == orgID || scope.ID == "*")
		}) {
			return stderr.ErrAuthorization{Err: fmt.Errorf("cannot grant %s without org-wide authority", operation.ID), Description: "role exceeds caller authority"}
		}
	}
	return nil
}

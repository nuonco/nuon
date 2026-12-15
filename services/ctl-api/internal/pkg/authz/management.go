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

func (c *Client) RequireAnyOrgOperation(ctx context.Context, orgID string, operations ...permissions.OperationID) error {
	authority, err := c.LoadManagementAuthority(ctx, orgID)
	if err != nil {
		return err
	}
	return authority.RequireAnyOrgOperation(orgID, operations...)
}

func RequireRequestOrgOperation(ctx cctx.ValueContext, orgID string, operations ...permissions.OperationID) error {
	authority, err := RequestAuthority(ctx)
	if err != nil {
		return stderr.ErrAuthorization{Err: err, Description: "organization access denied"}
	}
	return authority.RequireAnyOrgOperation(orgID, operations...)
}

func (c *Client) LoadManagementAuthority(ctx context.Context, orgID string) (*Authority, error) {
	contextOrg, err := cctx.OrgIDFromContext(ctx)
	if err != nil || contextOrg != orgID {
		return nil, stderr.ErrAuthorization{Err: fmt.Errorf("organization context does not match"), Description: "organization access denied"}
	}
	accountID, err := cctx.AccountIDFromContext(ctx)
	if err != nil || accountID == "" {
		return nil, stderr.ErrAuthorization{Err: fmt.Errorf("account context is required"), Description: "organization access denied"}
	}
	grants, err := c.LoadBindingGrants(ctx, orgID, accountID)
	if err != nil {
		return nil, err
	}
	catalog, err := permissions.DefaultCatalog()
	if err != nil {
		return nil, err
	}
	return &Authority{identity: Identity{AccountID: accountID, CredentialID: cctx.TokenIDFromContext(ctx), OrgID: orgID}, catalog: catalog, grants: grants}, nil
}

func (a *Authority) RequireAnyOrgOperation(orgID string, operations ...permissions.OperationID) error {
	_, err := a.MatchOrgOperation(orgID, operations...)
	return err
}

func (a *Authority) MatchOrgOperation(orgID string, operations ...permissions.OperationID) (Requirement, error) {
	if a == nil || a.identity.OrgID != orgID {
		return Requirement{}, stderr.ErrAuthorization{Err: fmt.Errorf("organization context does not match"), Description: "organization access denied"}
	}
	requirements := make([]Requirement, 0, len(operations))
	valid := len(operations) > 0
	target := permissions.Target{ResolvedTarget: permissions.ResolvedTarget{
		Scope: permissions.Scope{Kind: permissions.KindOrg, OrgID: orgID, ID: orgID},
	}}
	for _, operation := range operations {
		requirement := Requirement{Operation: operation, Target: target}
		match := a.Check(operation, target)
		if match.Matched {
			return requirement, nil
		}
		valid = valid && match.Reason == permissions.ReasonNoGrant
		requirements = append(requirements, requirement)
	}
	if !valid {
		return Requirement{}, stderr.ErrAuthorization{Err: fmt.Errorf("%w: invalid organization requirements", ErrDenied), Code: "authorization_unavailable", Description: "unable to establish the required organization access"}
	}
	return Requirement{}, a.permissionDenied("any_of", requirements)
}

func (c *Client) RequireRequestOrgRoleGrant(ctx context.Context, orgID, roleID string) error {
	authority, err := RequestAuthority(ctx)
	if err != nil {
		return stderr.ErrAuthorization{Err: err, Description: "organization access denied"}
	}
	if authority.identity.OrgID != orgID {
		return stderr.ErrAuthorization{Err: fmt.Errorf("organization context does not match"), Description: "organization access denied"}
	}
	var definition app.RoleDefinition
	if err := c.db.WithContext(ctx).Where(app.RoleDefinition{ID: roleID, OrgID: orgID}).Take(&definition).Error; err != nil {
		return err
	}
	return authority.RequireOrgRoleGrant(definition)
}

func (a *Authority) RequireOrgRoleGrant(definition app.RoleDefinition) error {
	orgID := definition.OrgID
	if a == nil || a.catalog == nil || a.identity.OrgID != orgID {
		return stderr.ErrAuthorization{Err: fmt.Errorf("organization context does not match"), Description: "organization access denied"}
	}
	candidate, err := definition.Definition().Compile(a.catalog, orgID, permissions.BindingScope{Kind: permissions.KindOrg, ID: orgID})
	if err != nil {
		return err
	}
	return a.RequireOrgGrant(orgID, candidate)
}

func (a *Authority) RequireOrgGrant(orgID string, candidate *permissions.CompiledGrant) error {
	if a == nil || a.catalog == nil || a.identity.OrgID != orgID {
		return stderr.ErrAuthorization{Err: fmt.Errorf("organization context does not match"), Description: "organization access denied"}
	}
	return RequireGrantAuthority(a.catalog, orgID, candidate, a.grants)
}

type GrantAuthorityError struct {
	Operation permissions.OperationID
}

func (e GrantAuthorityError) Error() string {
	return fmt.Sprintf("cannot grant %s without org-wide authority", e.Operation)
}

func (e GrantAuthorityError) Unwrap() error {
	return stderr.ErrAuthorization{Err: fmt.Errorf("%s", e.Error()), Code: "role_exceeds_caller_authority", RequiredPermission: string(e.Operation), Description: e.Error() + "; ask an organization administrator to review this assignment"}
}

func RequireGrantAuthority(catalog *permissions.Catalog, orgID string, candidate *permissions.CompiledGrant, grants []*permissions.CompiledGrant) error {
	if catalog == nil || candidate == nil {
		return stderr.ErrAuthorization{Err: fmt.Errorf("role grant authority requires a catalog and candidate"), Description: "role exceeds caller authority"}
	}
	operations := candidate.Operations()
	if len(operations) == 0 {
		return stderr.ErrAuthorization{Err: fmt.Errorf("candidate role grants no operations"), Description: "role exceeds caller authority"}
	}
	definitions := catalog.Operations()
	for _, id := range operations {
		index := slices.IndexFunc(definitions, func(operation permissions.OperationDefinition) bool { return operation.ID == id })
		if index == -1 {
			return stderr.ErrAuthorization{Err: fmt.Errorf("cannot grant unknown operation %s", id), Description: "role exceeds caller authority"}
		}
		operation := definitions[index]
		scopes, err := catalog.QueryScopes(operation.ID, operation.Targets[0], orgID, grants)
		if err != nil {
			return err
		}
		if !slices.ContainsFunc(scopes, func(scope permissions.BindingScope) bool {
			return scope.Kind == permissions.KindOrg && (scope.ID == orgID || scope.ID == "*")
		}) {
			return GrantAuthorityError{Operation: operation.ID}
		}
	}
	return nil
}

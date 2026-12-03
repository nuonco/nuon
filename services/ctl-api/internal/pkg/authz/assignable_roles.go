package authz

import (
	"context"
	"fmt"
	"strings"

	"github.com/nuonco/nuon/pkg/generics"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/roles"
)

// AssignableRoles returns the org's roles offerable on the given assignment
// surface (see app.RoleContext*), ordered by role type.
func (c *Client) AssignableRoles(ctx context.Context, orgID, roleContext string) ([]app.Role, error) {
	definitions, err := app.FindRoleDefinitions(c.db.WithContext(ctx).
		Where(app.RoleDefinition{OrgID: orgID}).
		Order("system_key"))
	if err != nil {
		return nil, fmt.Errorf("unable to list roles for org %s: %w", orgID, err)
	}

	assignable := make([]app.Role, 0, len(definitions))
	for _, definition := range definitions {
		role := CompatibilityRole(definition)
		if role != nil && (roleContext == "" || role.AllowsContext(roleContext)) {
			assignable = append(assignable, *role)
		}
	}
	return assignable, nil
}

func CompatibilityRole(definition app.RoleDefinition) *app.Role {
	if definition.SystemKey == nil || definition.WorkloadOnly {
		return nil
	}
	var roleType app.RoleType
	switch *definition.SystemKey {
	case roles.OrgAdmin:
		roleType = app.RoleTypeOrgAdmin
	case roles.OrgReader:
		roleType = app.RoleTypeOrgReadOnly
	default:
		return nil
	}
	return &app.Role{ID: definition.ID, OrgID: generics.NewNullString(definition.OrgID),
		RoleType: roleType, Title: definition.Title, Description: definition.Description, Managed: definition.Managed,
		Contexts: []string{app.RoleContextTeam, app.RoleContextServiceAccount, app.RoleContextAPIToken, app.RoleContextTrustPolicy}}
}

// ResolveAssignableRole validates that roleType is offerable on the given
// surface in the org and returns its role row. The error lists the roles that
// are assignable there.
func (c *Client) ResolveAssignableRole(ctx context.Context, orgID string, roleType app.RoleType, roleContext string) (*app.Role, error) {
	assignable, err := c.AssignableRoles(ctx, orgID, roleContext)
	if err != nil {
		return nil, err
	}

	types := make([]string, 0, len(assignable))
	for i := range assignable {
		if assignable[i].RoleType == roleType {
			return &assignable[i], nil
		}
		types = append(types, string(assignable[i].RoleType))
	}

	return nil, fmt.Errorf("invalid role %q: must be one of %s", roleType, strings.Join(types, ", "))
}

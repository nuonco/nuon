package helpers

import (
	"context"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
)

// AccountBindings loads assignments and their role definitions for management
// views, including stale bindings that customers may need to remove.
func (h *Helpers) AccountBindings(ctx context.Context, orgIDs, accountIDs []string) (map[string][]app.RoleBinding, error) {
	result := make(map[string][]app.RoleBinding, len(accountIDs))
	for _, id := range accountIDs {
		result[id] = []app.RoleBinding{}
	}
	if len(accountIDs) == 0 || len(orgIDs) == 0 {
		return result, nil
	}
	var bindings []app.RoleBinding
	if err := h.db.WithContext(ctx).Where(app.RoleBinding{PrincipalType: app.BindingPrincipalAccount}).
		Where("org_id IN ?", orgIDs).Where("principal_id IN ?", accountIDs).Order("org_id, created_at, id").Find(&bindings).Error; err != nil {
		return nil, err
	}
	roleIDs := make([]string, 0, len(bindings))
	for _, binding := range bindings {
		roleIDs = append(roleIDs, binding.RoleID)
	}
	var definitions []app.RoleDefinition
	if len(roleIDs) > 0 {
		var err error
		definitions, err = app.FindRoleDefinitions(h.db.WithContext(ctx).Where("org_id IN ?", orgIDs).Where("id IN ?", roleIDs))
		if err != nil {
			return nil, err
		}
	}
	roles := make(map[string]*app.RoleDefinition, len(definitions))
	for i := range definitions {
		roles[definitions[i].ID] = &definitions[i]
	}
	for _, binding := range bindings {
		if role := roles[binding.RoleID]; role != nil && role.OrgID == binding.OrgID {
			binding.Role = role
		}
		result[binding.PrincipalID] = append(result[binding.PrincipalID], binding)
	}
	return result, nil
}

// HydrateAccountBindings populates account responses with native assignments and
// compatibility labels for org presets. It clears legacy permission projections
// so the response reflects the assignments being displayed.
func (h *Helpers) HydrateAccountBindings(ctx context.Context, orgID string, accounts []app.Account) error {
	ids := make([]string, 0, len(accounts))
	for _, account := range accounts {
		ids = append(ids, account.ID)
	}
	bindings, err := h.AccountBindings(ctx, []string{orgID}, ids)
	if err != nil {
		return err
	}
	for i := range accounts {
		accounts[i].RoleBindings = bindings[accounts[i].ID]
		accounts[i].Roles = []app.Role{}
		accounts[i].OrgIDs = []string{}
		accounts[i].Orgs = nil
		accounts[i].AllPermissions = permissions.NewSet()
		accounts[i].Authority = nil
		if len(accounts[i].RoleBindings) > 0 {
			accounts[i].OrgIDs = []string{orgID}
		}
		seen := map[string]bool{}
		for _, binding := range accounts[i].RoleBindings {
			if binding.Role == nil || binding.ScopeKind != permissions.KindOrg || (binding.ScopeID != orgID && binding.ScopeID != "*") || seen[binding.RoleID] {
				continue
			}
			if role := authz.CompatibilityRole(*binding.Role); role != nil {
				accounts[i].Roles = append(accounts[i].Roles, *role)
				seen[binding.RoleID] = true
			}
		}
	}
	return nil
}

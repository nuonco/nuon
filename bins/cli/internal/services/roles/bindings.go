package roles

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/nuonco/nuon/bins/cli/internal/ui"
	"github.com/nuonco/nuon/sdks/nuon-go/models"
)

func (s *Service) requireOrg() error {
	if s.cfg.OrgID == "" {
		return &ui.CLIUserError{Msg: "current org is not set, use orgs select to set one"}
	}
	return nil
}

// ValidateBindingAssignment checks input shape only. Role eligibility, scope
// ownership and permission containment remain server-side decisions.
func ValidateBindingAssignment(assignment *models.AccountBindingAssignment) error {
	if assignment == nil || strings.TrimSpace(assignment.RoleID) == "" || assignment.Scope == nil || strings.TrimSpace(string(assignment.Scope.Kind)) == "" || strings.TrimSpace(assignment.Scope.ID) == "" {
		return fmt.Errorf("role_id, scope.kind and scope.id are required")
	}
	return nil
}

func (s *Service) Catalog(ctx context.Context, asJSON bool) error {
	if err := s.requireOrg(); err != nil {
		return ui.PrintError(err)
	}
	definitions, err := s.api.ListRoleDefinitions(ctx)
	if err != nil {
		return ui.PrintError(err)
	}
	if asJSON {
		ui.PrintJSON(definitions)
		return nil
	}
	rows := [][]string{{"ID", "SYSTEM KEY", "TITLE", "SCOPES", "MANAGED", "WORKLOAD ONLY", "PERMISSIONS", "DESCRIPTION"}}
	for _, role := range definitions {
		scopes := make([]string, len(role.Scopes))
		for i, scope := range role.Scopes {
			scopes[i] = string(scope)
		}
		rows = append(rows, []string{role.ID, string(role.SystemKey), role.Title, strings.Join(scopes, ", "), strconv.FormatBool(role.Managed), strconv.FormatBool(role.WorkloadOnly), strings.Join(role.Permissions, ", "), role.Description})
	}
	ui.NewListView().Render(rows)
	return nil
}

func (s *Service) ListBindings(ctx context.Context, accountID string, asJSON bool) error {
	if err := s.requireOrg(); err != nil {
		return ui.PrintError(err)
	}
	if strings.TrimSpace(accountID) == "" {
		return ui.PrintError(&ui.CLIUserError{Msg: "account-id is required"})
	}
	bindings, err := s.api.ListAccountBindings(ctx, accountID)
	if err != nil {
		return ui.PrintError(err)
	}
	if asJSON {
		ui.PrintJSON(bindings)
		return nil
	}
	rows := [][]string{{"ID", "PRINCIPAL", "ROLE ID", "TITLE", "SCOPE KIND", "SCOPE ID", "SOURCE"}}
	for _, binding := range bindings {
		title := ""
		if binding.Role != nil {
			title = binding.Role.Title
		}
		rows = append(rows, []string{binding.ID, binding.PrincipalID, binding.RoleID, title, string(binding.ScopeKind), binding.ScopeID, string(binding.Source)})
	}
	ui.NewListView().Render(rows)
	return nil
}

func (s *Service) GrantBinding(ctx context.Context, accountID, roleKey, roleID string, scope ScopeInput, asJSON bool) error {
	return s.assignBinding(ctx, accountID, "", roleKey, roleID, scope, asJSON)
}

func (s *Service) ReplaceBinding(ctx context.Context, accountID, bindingID, roleKey, roleID string, scope ScopeInput, asJSON bool) error {
	if strings.TrimSpace(bindingID) == "" {
		return ui.PrintError(&ui.CLIUserError{Msg: "binding-id is required"})
	}
	return s.assignBinding(ctx, accountID, bindingID, roleKey, roleID, scope, asJSON)
}

func (s *Service) assignBinding(ctx context.Context, accountID, bindingID, roleKey, roleID string, scopeInput ScopeInput, asJSON bool) error {
	if err := s.requireOrg(); err != nil {
		return ui.PrintError(err)
	}
	accountID = strings.TrimSpace(accountID)
	if accountID == "" {
		return ui.PrintError(&ui.CLIUserError{Msg: "account-id is required"})
	}
	bindingID = strings.TrimSpace(bindingID)
	assignment, err := ResolveBindingAssignment(ctx, s.api, s.cfg.OrgID, roleKey, roleID, scopeInput)
	if err != nil {
		return ui.PrintError(err)
	}

	committed, err := s.mutateAccess(ctx, accountID, func(snapshot *models.AccountAccountAccess) ([]*models.AccountAccessAssignment, error) {
		if bindingID == "" {
			desired := make([]*models.AccountAccessAssignment, 0, len(snapshot.Bindings)+1)
			exists := false
			for _, b := range snapshot.Bindings {
				if b == nil {
					continue
				}
				desired = append(desired, &models.AccountAccessAssignment{BindingID: b.ID})
				if b.Status == "valid" && b.RoleID == assignment.RoleID && b.ScopeKind == assignment.Scope.Kind && b.ScopeID == assignment.Scope.ID {
					exists = true
				}
			}
			if !exists {
				desired = append(desired, &models.AccountAccessAssignment{
					RoleID: assignment.RoleID,
					Scope:  assignment.Scope,
				})
			}
			return desired, nil
		}

		var target *models.AccountAccessBinding
		for _, b := range snapshot.Bindings {
			if b != nil && b.ID == bindingID {
				target = b
				break
			}
		}
		if target == nil {
			if isProtectedBinding(snapshot, bindingID) {
				return nil, &ui.CLIUserError{Msg: fmt.Sprintf("binding %q is protected and cannot be modified", bindingID)}
			}
			return nil, &ui.CLIUserError{Msg: fmt.Sprintf("binding %q not found in editable bindings for account %s", bindingID, accountID)}
		}

		unchanged := target.Status == "valid" && target.RoleID == assignment.RoleID && target.ScopeKind == assignment.Scope.Kind && target.ScopeID == assignment.Scope.ID
		desired := make([]*models.AccountAccessAssignment, 0, len(snapshot.Bindings))
		duplicateOther := false
		for _, b := range snapshot.Bindings {
			if b == nil {
				continue
			}
			if b.ID == bindingID && !unchanged {
				continue
			}
			desired = append(desired, &models.AccountAccessAssignment{BindingID: b.ID})
			if b.ID != bindingID && b.Status == "valid" && b.RoleID == assignment.RoleID && b.ScopeKind == assignment.Scope.Kind && b.ScopeID == assignment.Scope.ID {
				duplicateOther = true
			}
		}
		if !unchanged && !duplicateOther {
			desired = append(desired, &models.AccountAccessAssignment{
				RoleID: assignment.RoleID,
				Scope:  assignment.Scope,
			})
		}
		return desired, nil
	})
	if err != nil {
		return ui.PrintError(err)
	}

	binding := findCommittedBinding(committed, assignment.RoleID, assignment.Scope)
	if binding == nil {
		return ui.PrintError(fmt.Errorf("committed access snapshot did not contain the updated binding"))
	}
	if asJSON {
		ui.PrintJSON(binding)
		return nil
	}
	ui.NewGetView().Render([][]string{
		{"id", binding.ID}, {"principal_id", binding.PrincipalID}, {"role_id", binding.RoleID},
		{"scope_kind", string(binding.ScopeKind)}, {"scope_id", binding.ScopeID}, {"source", string(binding.Source)},
	})
	return nil
}

func (s *Service) RevokeBinding(ctx context.Context, accountID, bindingID string, asJSON bool) error {
	if err := s.requireOrg(); err != nil {
		return ui.PrintError(err)
	}
	accountID = strings.TrimSpace(accountID)
	bindingID = strings.TrimSpace(bindingID)
	if accountID == "" || bindingID == "" {
		return ui.PrintError(&ui.CLIUserError{Msg: "account-id and binding-id are required"})
	}

	_, err := s.mutateAccess(ctx, accountID, func(snapshot *models.AccountAccountAccess) ([]*models.AccountAccessAssignment, error) {
		found := false
		desired := make([]*models.AccountAccessAssignment, 0, len(snapshot.Bindings))
		for _, b := range snapshot.Bindings {
			if b == nil {
				continue
			}
			if b.ID == bindingID {
				found = true
				continue
			}
			desired = append(desired, &models.AccountAccessAssignment{BindingID: b.ID})
		}
		if !found {
			if isProtectedBinding(snapshot, bindingID) {
				return nil, &ui.CLIUserError{Msg: fmt.Sprintf("binding %q is protected and cannot be revoked", bindingID)}
			}
			return nil, &ui.CLIUserError{Msg: fmt.Sprintf("binding %q not found in editable bindings for account %s", bindingID, accountID)}
		}
		return desired, nil
	})
	if err != nil {
		return ui.PrintError(err)
	}
	if asJSON {
		ui.PrintJSON(map[string]string{"id": bindingID, "account_id": accountID, "status": "revoked"})
		return nil
	}
	ui.NewGetView().Render([][]string{{"id", bindingID}, {"account_id", accountID}, {"status", "revoked"}})
	return nil
}

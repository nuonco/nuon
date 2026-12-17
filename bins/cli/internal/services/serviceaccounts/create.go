package serviceaccounts

import (
	"context"
	"fmt"

	"github.com/nuonco/nuon/bins/cli/internal/services/roles"
	"github.com/nuonco/nuon/bins/cli/internal/ui"
	"github.com/nuonco/nuon/sdks/nuon-go/models"
)

func (s *Service) CreateServiceAccount(ctx context.Context, name, role string, asJSON bool) error {
	if s.cfg.OrgID == "" {
		s.printOrgNotSetMsg()
		return nil
	}

	view := ui.NewGetView()
	if name == "" {
		return view.Error(fmt.Errorf("name is required"))
	}
	if role == "" {
		return view.Error(fmt.Errorf("role is required"))
	}
	if !roles.IsLegacyOrgPreset(role) {
		return view.Error(roles.RoleNeedsScopeError(role))
	}

	account, err := s.api.CreateServiceAccount(ctx, &models.ServiceCreateServiceAccountRequest{
		Name: &name,
		Role: &role,
	})
	if err != nil {
		return view.Error(err)
	}

	if asJSON {
		ui.PrintJSON(account)
		return nil
	}

	rows := [][]string{
		{"id", account.ID},
		{"name", account.Name},
		{"email", account.Email},
	}
	bindings := roles.RoleBindingsToDisplay(account.RoleBindings)
	if len(bindings) == 0 {
		if legacyRole := roles.FormatRoleBindings(nil, account.Roles); legacyRole != "" {
			rows = append(rows, []string{"role", legacyRole})
		}
	}
	view.Render(rows)
	roles.RenderBindingTable(bindings, true)
	return nil
}

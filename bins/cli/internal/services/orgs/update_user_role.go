package orgs

import (
	"context"

	"github.com/nuonco/nuon/bins/cli/internal/services/roles"
	"github.com/nuonco/nuon/bins/cli/internal/ui"
	"github.com/nuonco/nuon/sdks/nuon-go/models"
)

func (s *Service) UpdateUserRole(ctx context.Context, accountID, role string, asJSON bool) error {
	view := ui.NewGetView()
	if s.cfg.OrgID == "" {
		return view.Error(&ui.CLIUserError{Msg: "current org is not set, use orgs select to set one"})
	}
	if accountID == "" {
		return view.Error(&ui.CLIUserError{Msg: "account-id is required"})
	}
	if role == "" {
		return view.Error(&ui.CLIUserError{Msg: "role is required"})
	}

	roleType := models.AppRoleType(role)
	account, err := s.api.UpdateOrgAccountRole(ctx, accountID, &models.ServiceUpdateOrgAccountRoleRequest{
		RoleType: &roleType,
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

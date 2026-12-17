package serviceaccounts

import (
	"context"

	"github.com/nuonco/nuon/bins/cli/internal/services/roles"
	"github.com/nuonco/nuon/bins/cli/internal/ui"
	"github.com/nuonco/nuon/sdks/nuon-go/models"
)

func (s *Service) ListServiceAccounts(ctx context.Context, includeRunners, includeStacks bool, offset, limit int, asJSON bool) error {
	if s.cfg.OrgID == "" {
		return ui.PrintError(&ui.CLIUserError{Msg: "current org is not set, use orgs select to set one"})
	}

	view := ui.NewListView()

	accounts, hasMore, err := s.api.ListServiceAccounts(ctx, includeRunners, includeStacks, &models.GetPaginatedQuery{
		Offset: offset,
		Limit:  limit,
	})
	if err != nil {
		return view.Error(err)
	}

	if asJSON {
		ui.PrintJSON(accounts)
		return nil
	}

	data := [][]string{
		{
			"ID",
			"NAME",
			"EMAIL",
			"ROLE BINDINGS",
			"CREATED AT",
		},
	}

	for _, a := range accounts {
		if a == nil {
			continue
		}
		data = append(data, []string{
			a.ID,
			a.Name,
			a.Email,
			roles.FormatRoleBindings(a.RoleBindings, a.Roles),
			a.CreatedAt,
		})
	}

	view.RenderPaging(data, offset, limit, hasMore)
	return nil
}

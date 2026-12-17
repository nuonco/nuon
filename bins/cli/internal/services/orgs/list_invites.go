package orgs

import (
	"context"

	"github.com/nuonco/nuon/bins/cli/internal/services/roles"
	"github.com/nuonco/nuon/bins/cli/internal/ui"
	"github.com/nuonco/nuon/sdks/nuon-go/models"
)

func (s *Service) ListInvites(ctx context.Context, offset, limit int, asJSON bool) error {
	if s.cfg.OrgID == "" {
		return ui.PrintError(&ui.CLIUserError{Msg: "current org is not set, use orgs select to set one"})
	}

	view := ui.NewListView()

	invites, hasMore, err := s.listInvites(ctx, offset, limit)
	if err != nil {
		return view.Error(err)
	}

	if asJSON {
		ui.PrintJSON(invites)
		return nil
	}

	var roleLabels map[string]string
	for _, invite := range invites {
		if invite != nil && len(invite.Bindings) > 0 {
			roleLabels, err = roles.LoadRoleLabelMap(ctx, s.api)
			if err != nil {
				return view.Error(err)
			}
			break
		}
	}

	data := [][]string{
		{
			"ID",
			"EMAIL",
			"STATUS",
			"ROLE BINDINGS",
		},
	}

	for _, invite := range invites {
		if invite == nil {
			continue
		}
		data = append(data, []string{
			invite.ID,
			invite.Email,
			string(invite.Status),
			roles.FormatInviteBindings(invite.Bindings, invite.RoleType, roleLabels),
		})
	}
	view.RenderPaging(data, offset, limit, hasMore)
	return nil
}

func (s *Service) listInvites(ctx context.Context, offset, limit int) ([]*models.AppOrgInvite, bool, error) {
	invites, hasMore, err := s.api.GetOrgInvites(ctx, &models.GetPaginatedQuery{
		Offset: offset,
		Limit:  limit,
	})
	if err != nil {
		return nil, hasMore, err
	}
	return invites, hasMore, nil
}

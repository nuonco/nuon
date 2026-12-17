package orgs

import (
	"context"

	"github.com/nuonco/nuon/bins/cli/internal/services/roles"
	"github.com/nuonco/nuon/bins/cli/internal/ui"
	"github.com/nuonco/nuon/sdks/nuon-go/models"
)

func (s *Service) ListMembers(ctx context.Context, offset, limit int, search string, asJSON bool) error {
	if s.cfg.OrgID == "" {
		return ui.PrintError(&ui.CLIUserError{Msg: "current org is not set, use orgs select to set one"})
	}

	view := ui.NewListView()
	members, hasMore, err := s.api.GetOrgMembers(ctx, &models.GetPaginatedQuery{
		Offset: offset,
		Limit:  limit,
		Q:      search,
	})
	if err != nil {
		return view.Error(err)
	}

	if asJSON {
		ui.PrintJSON(members)
		return nil
	}

	var roleLabels map[string]string
	for _, m := range members {
		if m != nil && len(m.InviteBindings) > 0 {
			roleLabels, err = roles.LoadRoleLabelMap(ctx, s.api)
			if err != nil {
				return view.Error(err)
			}
			break
		}
	}

	data := [][]string{
		{
			"ACCOUNT ID",
			"EMAIL",
			"NAME",
			"STATUS",
			"ROLE BINDINGS",
		},
	}

	for _, m := range members {
		if m == nil {
			continue
		}
		accountID := m.AccountID
		if accountID == "" {
			accountID = "-"
		}
		data = append(data, []string{
			accountID,
			m.Email,
			m.Name,
			string(m.Status),
			memberAccess(m, roleLabels),
		})
	}
	view.RenderPaging(data, offset, limit, hasMore)
	return nil
}

func memberAccess(member *models.AppOrgMember, roleLabels map[string]string) string {
	if len(member.RoleBindings) > 0 {
		return roles.FormatRoleBindings(member.RoleBindings, nil)
	}
	if len(member.InviteBindings) > 0 {
		return roles.FormatInviteBindings(member.InviteBindings, member.RoleType, roleLabels)
	}
	return string(member.RoleType)
}

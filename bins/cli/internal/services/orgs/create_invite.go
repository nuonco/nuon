package orgs

import (
	"context"
	"fmt"
	"strings"

	"github.com/nuonco/nuon/bins/cli/internal/services/roles"
	"github.com/nuonco/nuon/bins/cli/internal/ui"
	"github.com/nuonco/nuon/sdks/nuon-go/models"
)

func (s *Service) CreateInvite(ctx context.Context, email, role, roleID string, scopeInput roles.ScopeInput, asJSON bool) error {
	view := ui.NewGetView()
	if email == "" {
		return view.Error(fmt.Errorf("email is required"))
	}
	role = strings.TrimSpace(role)
	roleID = strings.TrimSpace(roleID)

	req := &models.ServiceCreateOrgInviteRequest{
		Email: &email,
	}
	var bindings []*models.AppOrgInviteBinding
	if scopeInput.Any() || roleID != "" {
		assignment, err := roles.ResolveBindingAssignment(ctx, s.api, s.cfg.OrgID, role, roleID, scopeInput)
		if err != nil {
			return view.Error(err)
		}
		bindings = []*models.AppOrgInviteBinding{{
			RoleID: assignment.RoleID,
			Scope:  assignment.Scope,
		}}
	} else if role != "" {
		switch models.AppRoleType(role) {
		case models.AppRoleTypeOrgAdmin, models.AppRoleTypeOrgReadOnly:
			req.RoleType = models.AppRoleType(role)
		default:
			return view.Error(&ui.CLIUserError{Msg: fmt.Sprintf("%s needs a scope (--org, --app-id, --install-id, --all-apps, --all-installs, or --scope-kind and --scope-id); only the legacy org_admin and org_read_only presets work without a scope", role)})
		}
	}

	var invite *models.AppOrgInvite
	var err error
	if bindings != nil {
		invite, err = s.api.CreateScopedOrgInvite(ctx, &models.ServiceCreateScopedOrgInviteRequest{Email: &email, Bindings: bindings})
	} else {
		invite, err = s.api.CreateOrgInvite(ctx, req)
	}
	if err != nil {
		return view.Error(err)
	}

	if asJSON {
		ui.PrintJSON(invite)
		return nil
	}

	data := [][]string{
		{
			"ID",
			"EMAIL",
			"STATUS",
			"ACCESS",
		},
		{
			invite.ID,
			invite.Email,
			string(invite.Status),
			inviteAccess(invite),
		},
	}
	view.Render(data)
	return nil
}

func inviteAccess(invite *models.AppOrgInvite) string {
	if invite.Bindings == nil {
		return string(invite.RoleType)
	}
	access := make([]string, 0, len(invite.Bindings))
	for _, binding := range invite.Bindings {
		if binding.Scope == nil {
			continue
		}
		access = append(access, fmt.Sprintf("%s@%s:%s", binding.RoleID, binding.Scope.Kind, binding.Scope.ID))
	}
	return strings.Join(access, ", ")
}

package orgs

import (
	"context"
	"fmt"
	"os"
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
	var roleLabels map[string]string
	if scopeInput.Any() || roleID != "" {
		assignment, err := roles.ResolveBindingAssignment(ctx, s.api, s.cfg.OrgID, role, roleID, scopeInput)
		if err != nil {
			return view.Error(err)
		}
		if key := strings.TrimSpace(role); key != "" {
			roleLabels = map[string]string{assignment.RoleID: key}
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

	if len(invite.Bindings) > 0 && roleLabels == nil {
		var labelErr error
		roleLabels, labelErr = roles.LoadRoleLabelMap(ctx, s.api)
		if labelErr != nil {
			fmt.Fprintln(os.Stderr, "Warning: invite was created, but role names could not be loaded; showing role IDs instead.")
		}
	}

	if len(invite.Bindings) > 0 {
		view.Render([][]string{
			{"ID", "EMAIL", "STATUS"},
			{invite.ID, invite.Email, string(invite.Status)},
		})
		roles.RenderBindingTable(roles.InviteBindingsToDisplay(invite.Bindings, roleLabels), false)
		return nil
	}

	view.Render([][]string{
		{"ID", "EMAIL", "STATUS", "ROLE"},
		{invite.ID, invite.Email, string(invite.Status), string(invite.RoleType)},
	})
	return nil
}

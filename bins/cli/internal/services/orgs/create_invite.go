package orgs

import (
	"context"
	"fmt"
	"strings"

	"github.com/nuonco/nuon/bins/cli/internal/ui"
	"github.com/nuonco/nuon/sdks/nuon-go/models"
)

func (s *Service) CreateInvite(ctx context.Context, email, role, roleID, scopeKind, scopeID string, asJSON bool) error {
	view := ui.NewGetView()
	if email == "" {
		return view.Error(fmt.Errorf("email is required"))
	}

	req := &models.ServiceCreateOrgInviteRequest{
		Email: &email,
	}
	var bindings []*models.AppOrgInviteBinding
	if role != "" {
		if scopeKind == "" && scopeID == "" {
			switch models.AppRoleType(role) {
			case models.AppRoleTypeOrgAdmin, models.AppRoleTypeOrgReadOnly:
				req.RoleType = models.AppRoleType(role)
			default:
				return view.Error(&ui.CLIUserError{Msg: fmt.Sprintf("%s needs --scope-kind and --scope-id; only the legacy org_admin and org_read_only presets work without a scope", role)})
			}
		} else {
			id, err := s.standardRoleID(ctx, role)
			if err != nil {
				return view.Error(err)
			}
			roleID = id
		}
	}
	if roleID != "" {
		if scopeID == "" && scopeKind == "org" {
			scopeID = s.cfg.OrgID
		}
		if scopeKind == "" || scopeID == "" {
			return view.Error(&ui.CLIUserError{Msg: "a standard role needs --scope-kind and --scope-id"})
		}
		bindings = []*models.AppOrgInviteBinding{{
			RoleID: roleID,
			Scope:  &models.PermissionsBindingScope{Kind: models.PermissionsResourceKind(scopeKind), ID: scopeID},
		}}
	} else if scopeKind != "" || scopeID != "" {
		return view.Error(&ui.CLIUserError{Msg: "--scope-kind and --scope-id need --role or --role-id"})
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

func (s *Service) standardRoleID(ctx context.Context, key string) (string, error) {
	definitions, err := s.api.ListRoleDefinitions(ctx)
	if err != nil {
		return "", err
	}
	keys := []string{}
	for _, definition := range definitions {
		if definition.SystemKey == "" || definition.WorkloadOnly {
			continue
		}
		if string(definition.SystemKey) == key {
			return definition.ID, nil
		}
		keys = append(keys, string(definition.SystemKey))
	}
	return "", &ui.CLIUserError{Msg: fmt.Sprintf("unknown role %q; use one of %s", key, strings.Join(keys, ", "))}
}

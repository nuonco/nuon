package helpers

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/nuonco/nuon/pkg/generics"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/roles"
)

func TestOrgRoleType(t *testing.T) {
	const orgID, accountID = "org_abc", "account_abc"
	admin, reader, scoped := roles.OrgAdmin, roles.OrgReader, roles.AppReader
	binding := func(org string, key roles.Key, kind permissions.ResourceKind) app.RoleBinding {
		return app.RoleBinding{OrgID: org, PrincipalID: accountID, PrincipalType: app.BindingPrincipalAccount,
			ScopeKind: kind, ScopeID: org, Role: &app.RoleDefinition{OrgID: org, SystemKey: &key}}
	}
	testCases := map[string]struct {
		bindings []app.RoleBinding
		want     app.RoleType
	}{
		"admin":                        {bindings: []app.RoleBinding{binding(orgID, admin, permissions.KindOrg)}, want: app.RoleTypeOrgAdmin},
		"reader":                       {bindings: []app.RoleBinding{binding(orgID, reader, permissions.KindOrg)}, want: app.RoleTypeOrgReadOnly},
		"other org":                    {bindings: []app.RoleBinding{binding("other", admin, permissions.KindOrg)}},
		"scope only":                   {bindings: []app.RoleBinding{binding(orgID, scoped, permissions.KindApp)}},
		"admin wins":                   {bindings: []app.RoleBinding{binding(orgID, reader, permissions.KindOrg), binding(orgID, admin, permissions.KindOrg)}, want: app.RoleTypeOrgAdmin},
		"legacy role is not authority": {},
	}
	h := &Helpers{}
	for name, tc := range testCases {
		t.Run(name, func(t *testing.T) {
			acct := &app.Account{ID: accountID, RoleBindings: tc.bindings,
				Roles: []app.Role{{OrgID: generics.NewNullString(orgID), RoleType: app.RoleTypeOrgAdmin}}}
			assert.Equal(t, tc.want, OrgRoleType(acct, orgID))
			assert.Equal(t, tc.want == app.RoleTypeOrgAdmin, h.IsOrgAdmin(acct, orgID))
		})
	}
}

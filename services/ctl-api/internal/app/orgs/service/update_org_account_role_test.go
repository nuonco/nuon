package service

import (
	"net/http"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/account"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/roles"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
	"github.com/nuonco/nuon/services/ctl-api/tests"
)

func (s *CreateOrgInviteTestSuite) TestUpdateOrgAccountRoleLastValidAdmin() {
	for name, tc := range map[string]struct {
		column string
		value  string
		status int
	}{
		"valid last admin":       {status: http.StatusBadRequest},
		"unsupported permission": {column: "permissions", value: `["unknown.operation"]`, status: http.StatusOK},
		"object permissions":     {column: "permissions", value: `{}`, status: http.StatusOK},
		"object scopes":          {column: "scopes", value: `{}`, status: http.StatusOK},
	} {
		s.Run(name, func() {
			s.setupTestData()
			ctx := cctx.SetOrgContext(cctx.SetAccountContext(s.T().Context(), s.testAcc), s.testOrg)
			db := s.service.DB.WithContext(ctx)
			client := account.New(account.Params{DB: s.service.DB})
			admin, err := s.service.AuthzClient.StandardRole(ctx, s.testOrg.ID, roles.OrgAdmin)
			require.NoError(s.T(), err)
			callerRole := *admin
			callerRole.ID, callerRole.SystemKey, callerRole.Managed = "", nil, false
			callerRole.Title = "Acme membership manager"
			require.NoError(s.T(), db.Create(&callerRole).Error)
			require.NoError(s.T(), db.Create(&app.RoleBinding{OrgID: s.testOrg.ID, PrincipalType: app.BindingPrincipalAccount,
				PrincipalID: s.testAcc.ID, RoleID: callerRole.ID, ScopeKind: permissions.KindOrg, ScopeID: s.testOrg.ID, Source: app.BindingSourceCustomer}).Error)
			member := s.service.Seeder.CreateAccount(ctx, s.T())
			require.NoError(s.T(), client.AddOrgRole(ctx, s.testOrg.ID, member.ID, app.RoleTypeOrgAdmin))
			require.NoError(s.T(), db.Where(app.RoleBinding{OrgID: s.testOrg.ID, PrincipalID: s.testAcc.ID, RoleID: admin.ID}).Delete(&app.RoleBinding{}).Error)
			var original app.RoleBinding
			require.NoError(s.T(), db.Where(app.RoleBinding{OrgID: s.testOrg.ID, PrincipalID: member.ID}).Take(&original).Error)
			if tc.column != "" {
				require.NoError(s.T(), db.Model(admin).UpdateColumn(tc.column, gorm.Expr("?::jsonb", tc.value)).Error)
			}
			s.router = tests.NewTestRouter(tests.RouterOptions{L: s.service.L, DB: s.service.DB, TestOrg: s.testOrg, TestAcc: s.testAcc, NativeAuth: true})
			require.NoError(s.T(), s.orgsService.RegisterPublicRoutes(s.router))
			rr := s.makeRequest(http.MethodPatch, "/v1/orgs/current/accounts/"+member.ID+"/role", UpdateOrgAccountRoleRequest{RoleType: app.RoleTypeOrgReadOnly})
			require.Equal(s.T(), tc.status, rr.Code, rr.Body.String())
			var bindings []app.RoleBinding
			require.NoError(s.T(), db.Where(app.RoleBinding{OrgID: s.testOrg.ID, PrincipalID: member.ID}).Find(&bindings).Error)
			require.Len(s.T(), bindings, 1)
			if tc.status == http.StatusBadRequest {
				require.Contains(s.T(), rr.Body.String(), "promote another member")
				require.Equal(s.T(), original, bindings[0])
			} else {
				reader, err := s.service.AuthzClient.StandardRole(ctx, s.testOrg.ID, roles.OrgReader)
				require.NoError(s.T(), err)
				require.Equal(s.T(), reader.ID, bindings[0].RoleID)
			}
		})
	}
}

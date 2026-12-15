package service

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/pkg/shortid/domains"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/account"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/roles"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
	"github.com/nuonco/nuon/services/ctl-api/tests"
)

func (s *AccountsServiceTestSuite) TestNativeBindingsLifecycle() {
	s.makeOrgAdmin()
	s.useBearerAccount(s.testAcc)
	_, target := s.service.Seeder.EnsureAccount(context.Background(), s.T())
	client := s.service.AccountsService.acctClient
	require.NoError(s.T(), client.AddOrgRole(s.ctx, s.testOrg.ID, target.ID, app.RoleTypeOrgReadOnly))
	appRole, err := s.service.AccountsService.authzClient.StandardRole(s.ctx, s.testOrg.ID, roles.AppReader)
	require.NoError(s.T(), err)
	installRole, err := s.service.AccountsService.authzClient.StandardRole(s.ctx, s.testOrg.ID, roles.InstallReader)
	require.NoError(s.T(), err)
	resource := s.service.Seeder.CreateApp(s.ctx, s.T())
	path := "/v1/accounts/" + target.ID + "/bindings"

	list := s.makeRequest(http.MethodGet, "/v1/role-definitions", nil)
	s.T().Logf("Status: %d, Body: %s", list.Code, list.Body.String())
	require.Equal(s.T(), http.StatusOK, list.Code)
	var definitions []app.RoleDefinition
	require.NoError(s.T(), json.Unmarshal(list.Body.Bytes(), &definitions))
	require.Len(s.T(), definitions, len(roles.Definitions()))
	for _, definition := range definitions {
		require.Equal(s.T(), s.testOrg.ID, definition.OrgID)
	}
	compatibility := s.makeRequest(http.MethodGet, "/v1/roles?context=team", nil)
	require.Equal(s.T(), http.StatusOK, compatibility.Code, compatibility.Body.String())
	var legacy []app.Role
	require.NoError(s.T(), json.Unmarshal(compatibility.Body.Bytes(), &legacy))
	require.Len(s.T(), legacy, 2)
	require.Equal(s.T(), app.RoleTypeOrgAdmin, legacy[0].RoleType)
	require.Equal(s.T(), app.RoleTypeOrgReadOnly, legacy[1].RoleType)

	assignment := account.BindingAssignment{RoleID: appRole.ID, Scope: permissions.BindingScope{Kind: permissions.KindApp, ID: resource.ID}}
	grant := s.makeRequest(http.MethodPost, path, assignment)
	s.T().Logf("Status: %d, Body: %s", grant.Code, grant.Body.String())
	require.Equal(s.T(), http.StatusCreated, grant.Code)
	var binding app.RoleBinding
	require.NoError(s.T(), json.Unmarshal(grant.Body.Bytes(), &binding))
	require.Equal(s.T(), app.BindingSourceCustomer, binding.Source)
	require.NotNil(s.T(), binding.Role)
	require.Equal(s.T(), appRole.ID, binding.Role.ID)
	var stored app.RoleBinding
	require.NoError(s.T(), s.service.DB.Where(app.RoleBinding{ID: binding.ID}).Take(&stored).Error)
	require.Equal(s.T(), target.ID, stored.PrincipalID)

	duplicate := s.makeRequest(http.MethodPost, path, assignment)
	require.Equal(s.T(), http.StatusCreated, duplicate.Code, duplicate.Body.String())
	var same app.RoleBinding
	require.NoError(s.T(), json.Unmarshal(duplicate.Body.Bytes(), &same))
	require.Equal(s.T(), binding.ID, same.ID)

	assignment.RoleID = installRole.ID
	replaced := s.makeRequest(http.MethodPatch, path+"/"+binding.ID, assignment)
	require.Equal(s.T(), http.StatusOK, replaced.Code, replaced.Body.String())
	var replacement app.RoleBinding
	require.NoError(s.T(), json.Unmarshal(replaced.Body.Bytes(), &replacement))
	require.NotEqual(s.T(), binding.ID, replacement.ID)
	var count int64
	require.NoError(s.T(), s.service.DB.Model(&app.RoleBinding{}).Where(app.RoleBinding{ID: binding.ID}).Count(&count).Error)
	require.Zero(s.T(), count)
	require.NoError(s.T(), s.service.DB.Model(&app.RoleBinding{}).Where(app.RoleBinding{ID: replacement.ID}).Count(&count).Error)
	require.EqualValues(s.T(), 1, count)

	listed := s.makeRequest(http.MethodGet, path, nil)
	require.Equal(s.T(), http.StatusOK, listed.Code, listed.Body.String())
	var bindings []app.RoleBinding
	require.NoError(s.T(), json.Unmarshal(listed.Body.Bytes(), &bindings))
	require.Len(s.T(), bindings, 2)
	for _, item := range bindings {
		require.NotNil(s.T(), item.Role)
		require.Equal(s.T(), s.testOrg.ID, item.Role.OrgID)
	}
	for i := 0; i < 2; i++ {
		revoked := s.makeRequest(http.MethodDelete, path+"/"+replacement.ID, nil)
		require.Equal(s.T(), http.StatusNoContent, revoked.Code, revoked.Body.String())
	}
	require.NoError(s.T(), s.service.DB.Model(&app.RoleBinding{}).Where(app.RoleBinding{ID: replacement.ID}).Count(&count).Error)
	require.Zero(s.T(), count)
}

func (s *AccountsServiceTestSuite) TestNativeBindingsDenyControls() {
	s.makeOrgAdmin()
	s.useBearerAccount(s.testAcc)
	_, target := s.service.Seeder.EnsureAccount(context.Background(), s.T())
	_, other := s.service.Seeder.EnsureAccount(context.Background(), s.T())
	client := s.service.AccountsService.acctClient
	require.NoError(s.T(), client.AddOrgRole(s.ctx, s.testOrg.ID, target.ID, app.RoleTypeOrgReadOnly))
	require.NoError(s.T(), client.AddOrgRole(s.ctx, s.testOrg.ID, other.ID, app.RoleTypeOrgReadOnly))
	role, err := s.service.AccountsService.authzClient.StandardRole(s.ctx, s.testOrg.ID, roles.AppReader)
	require.NoError(s.T(), err)
	resource := s.service.Seeder.CreateApp(s.ctx, s.T())
	assignment := account.BindingAssignment{RoleID: role.ID, Scope: permissions.BindingScope{Kind: permissions.KindApp, ID: resource.ID}}
	binding, err := client.GrantBinding(s.ctx, s.testOrg.ID, target.ID, assignment)
	require.NoError(s.T(), err)
	foreignCtx, foreign := s.service.Seeder.EnsureOrg(s.ctx, s.T())
	require.NoError(s.T(), s.service.AccountsService.authzClient.EnsureStandardRoles(foreignCtx, foreign.ID))
	foreignRole, err := s.service.AccountsService.authzClient.StandardRole(foreignCtx, foreign.ID, roles.AppReader)
	require.NoError(s.T(), err)
	foreignResource := s.service.Seeder.CreateApp(foreignCtx, s.T())
	_, outsider := s.service.Seeder.EnsureAccount(context.Background(), s.T())
	workload, err := s.service.AccountsService.authzClient.StandardRole(s.ctx, s.testOrg.ID, roles.Runner)
	require.NoError(s.T(), err)
	testCases := map[string]struct {
		method     string
		principal  string
		binding    string
		assignment account.BindingAssignment
		status     int
	}{
		"other principal binding": {http.MethodPatch, other.ID, binding.ID, assignment, http.StatusNotFound},
		"other principal revoke":  {http.MethodDelete, other.ID, binding.ID, assignment, http.StatusNotFound},
		"foreign role":            {http.MethodPost, target.ID, "", account.BindingAssignment{RoleID: foreignRole.ID, Scope: assignment.Scope}, http.StatusNotFound},
		"foreign scope":           {http.MethodPost, target.ID, "", account.BindingAssignment{RoleID: role.ID, Scope: permissions.BindingScope{Kind: permissions.KindApp, ID: foreignResource.ID}}, http.StatusNotFound},
		"not a member":            {http.MethodPost, outsider.ID, "", assignment, http.StatusNotFound},
		"own bindings":            {http.MethodPost, s.testAcc.ID, "", assignment, http.StatusForbidden},
		"workload role":           {http.MethodPost, target.ID, "", account.BindingAssignment{RoleID: workload.ID, Scope: assignment.Scope}, http.StatusBadRequest},
	}
	for name, tc := range testCases {
		s.Run(name, func() {
			path := "/v1/accounts/" + tc.principal + "/bindings"
			if tc.binding != "" {
				path += "/" + tc.binding
			}
			rr := s.makeRequest(tc.method, path, tc.assignment)
			s.T().Logf("Status: %d, Body: %s", rr.Code, rr.Body.String())
			require.Equal(s.T(), tc.status, rr.Code)
			var count int64
			require.NoError(s.T(), s.service.DB.Model(&app.RoleBinding{}).Where(app.RoleBinding{ID: binding.ID}).Count(&count).Error)
			require.EqualValues(s.T(), 1, count)
		})
	}

	readerRouter := tests.NewTestRouter(tests.RouterOptions{L: s.service.L, DB: s.service.DB, TestOrg: s.testOrg, TestAcc: other, NativeAuth: true})
	require.NoError(s.T(), s.service.AccountsService.RegisterPublicRoutes(readerRouter))
	denied := serveJSON(readerRouter, http.MethodPost, "/v1/accounts/"+target.ID+"/bindings", assignment)
	require.Equal(s.T(), http.StatusForbidden, denied.Code, denied.Body.String())
	foreignRouter := tests.NewTestRouter(tests.RouterOptions{L: s.service.L, DB: s.service.DB, TestOrg: foreign, TestAcc: s.testAcc, NativeAuth: true})
	require.NoError(s.T(), s.service.AccountsService.RegisterPublicRoutes(foreignRouter))
	denied = serveJSON(foreignRouter, http.MethodGet, "/v1/accounts/"+target.ID+"/bindings", nil)
	require.Equal(s.T(), http.StatusForbidden, denied.Code, denied.Body.String())

	// A foreign admin cannot probe or lock this org's service accounts by revoking their bindings.
	serviceAccount, err := client.CreateOrgServiceAccount(s.ctx, s.testOrg.ID, domains.NewAccountID(), "acme", app.RoleTypeOrgReadOnly)
	require.NoError(s.T(), err)
	var serviceBinding app.RoleBinding
	require.NoError(s.T(), s.service.DB.Where(app.RoleBinding{OrgID: s.testOrg.ID, PrincipalID: serviceAccount.ID}).Take(&serviceBinding).Error)
	require.NoError(s.T(), client.AddOrgRole(foreignCtx, foreign.ID, s.testAcc.ID, app.RoleTypeOrgAdmin))
	denied = serveJSON(foreignRouter, http.MethodDelete, "/v1/accounts/"+serviceAccount.ID+"/bindings/"+serviceBinding.ID, nil)
	require.Equal(s.T(), http.StatusNotFound, denied.Code, denied.Body.String())
	require.NoError(s.T(), s.service.DB.Where(app.RoleBinding{ID: serviceBinding.ID}).Take(&app.RoleBinding{}).Error)
}

func (s *AccountsServiceTestSuite) TestNativeScopedServiceAccounts() {
	s.makeOrgAdmin()
	s.useBearerAccount(s.testAcc)
	role, err := s.service.AccountsService.authzClient.StandardRole(s.ctx, s.testOrg.ID, roles.AppReader)
	require.NoError(s.T(), err)
	resource := s.service.Seeder.CreateApp(s.ctx, s.T())
	assignment := account.BindingAssignment{RoleID: role.ID, Scope: permissions.BindingScope{Kind: permissions.KindApp, ID: resource.ID}}
	for name, body := range map[string]any{
		"empty":                   map[string]any{"name": "acme", "bindings": []any{}},
		"neither":                 map[string]any{"name": "acme"},
		"both":                    map[string]any{"name": "acme", "role": "org_admin", "bindings": []account.BindingAssignment{assignment}},
		"role and empty bindings": map[string]any{"name": "acme", "role": "org_admin", "bindings": []any{}},
	} {
		s.Run(name, func() {
			before := s.countServiceAccounts()
			rr := s.makeRequest(http.MethodPost, "/v1/service-accounts", body)
			require.Equal(s.T(), http.StatusBadRequest, rr.Code, rr.Body.String())
			require.Equal(s.T(), before, s.countServiceAccounts())
		})
	}
	var ids []string
	for _, name := range []string{"acme-first", "acme-second"} {
		rr := s.makeRequest(http.MethodPost, "/v1/service-accounts", CreateServiceAccountRequest{Name: name, Bindings: []account.BindingAssignment{assignment}})
		s.T().Logf("Status: %d, Body: %s", rr.Code, rr.Body.String())
		require.Equal(s.T(), http.StatusCreated, rr.Code)
		var acct app.Account
		require.NoError(s.T(), json.Unmarshal(rr.Body.Bytes(), &acct))
		require.Empty(s.T(), acct.Roles)
		require.Len(s.T(), acct.RoleBindings, 1)
		require.Equal(s.T(), role.ID, acct.RoleBindings[0].RoleID)
		require.NotNil(s.T(), acct.RoleBindings[0].Role)
		ids = append(ids, acct.ID)
	}
	first := s.makeRequest(http.MethodGet, "/v1/service-accounts?management=user&limit=1", nil)
	require.Equal(s.T(), http.StatusOK, first.Code, first.Body.String())
	var page []ServiceAccount
	require.NoError(s.T(), json.Unmarshal(first.Body.Bytes(), &page))
	require.Len(s.T(), page, 1)
	require.Len(s.T(), page[0].RoleBindings, 1)
	require.False(s.T(), page[0].SystemAccount)
	second := s.makeRequest(http.MethodGet, "/v1/service-accounts?management=user&limit=1&offset=1", nil)
	require.Equal(s.T(), http.StatusOK, second.Code, second.Body.String())
	var next []ServiceAccount
	require.NoError(s.T(), json.Unmarshal(second.Body.Bytes(), &next))
	require.Len(s.T(), next, 1)
	require.NotEqual(s.T(), page[0].ID, next[0].ID)
	require.ElementsMatch(s.T(), ids, []string{page[0].ID, next[0].ID})

	updated := s.makeRequest(http.MethodPatch, "/v1/service-accounts/"+ids[0]+"/role", UpdateServiceAccountRoleRequest{Role: string(app.RoleTypeOrgReadOnly)})
	require.Equal(s.T(), http.StatusOK, updated.Code, updated.Body.String())
	var acct app.Account
	require.NoError(s.T(), json.Unmarshal(updated.Body.Bytes(), &acct))
	require.Len(s.T(), acct.RoleBindings, 2)
	var count int64
	require.NoError(s.T(), s.service.DB.Model(&app.RoleBinding{}).Where(app.RoleBinding{PrincipalID: ids[0], RoleID: role.ID}).Count(&count).Error)
	require.EqualValues(s.T(), 1, count)

	_, foreignAcc := s.service.Seeder.EnsureAccount(context.Background(), s.T())
	foreignCtx, foreignOrg := s.service.Seeder.EnsureOrg(cctx.SetAccountContext(s.ctx, foreignAcc), s.T())
	require.NoError(s.T(), s.service.AccountsService.authzClient.EnsureStandardRoles(foreignCtx, foreignOrg.ID))
	_, err = s.service.AccountsService.acctClient.CreateOrgServiceAccount(foreignCtx, foreignOrg.ID, domains.NewAccountID(), "acme-foreign", app.RoleTypeOrgReadOnly)
	require.NoError(s.T(), err)
	listed := s.makeRequest(http.MethodGet, "/v1/service-accounts?management=all", nil)
	require.Equal(s.T(), http.StatusOK, listed.Code, listed.Body.String())
	require.NoError(s.T(), json.Unmarshal(listed.Body.Bytes(), &page))
	require.Len(s.T(), page, 2)
	updated = s.makeRequest(http.MethodPatch, "/v1/service-accounts/"+ids[0], UpdateServiceAccountRequest{Name: "acme-renamed"})
	require.Equal(s.T(), http.StatusOK, updated.Code, updated.Body.String())
	var stored app.Account
	require.NoError(s.T(), s.service.DB.Where(app.Account{ID: ids[0]}).Take(&stored).Error)
	require.Equal(s.T(), "acme-renamed", stored.Name)
	purposes := s.makeRequest(http.MethodGet, "/v1/service-accounts/purposes", nil)
	require.Equal(s.T(), http.StatusOK, purposes.Code, purposes.Body.String())
	var purposeNames []string
	require.NoError(s.T(), json.Unmarshal(purposes.Body.Bytes(), &purposeNames))
	require.Empty(s.T(), purposeNames)
	deleted := s.makeRequest(http.MethodDelete, "/v1/service-accounts/"+ids[0], nil)
	require.Equal(s.T(), http.StatusAccepted, deleted.Code, deleted.Body.String())
	require.NoError(s.T(), s.service.DB.Model(&app.RoleBinding{}).Where(app.RoleBinding{OrgID: s.testOrg.ID, PrincipalID: ids[0]}).Count(&count).Error)
	require.Zero(s.T(), count)
}

func (s *AccountsServiceTestSuite) TestNativeBindingReadCapabilities() {
	s.makeOrgAdmin()
	_, member := s.service.Seeder.EnsureAccount(context.Background(), s.T())
	require.NoError(s.T(), s.service.AccountsService.acctClient.AddOrgRole(s.ctx, s.testOrg.ID, member.ID, app.RoleTypeOrgReadOnly))
	svc, err := s.service.AccountsService.acctClient.CreateOrgServiceAccount(s.ctx, s.testOrg.ID, domains.NewAccountID(), "acme", app.RoleTypeOrgReadOnly)
	require.NoError(s.T(), err)
	for name, operation := range map[string]permissions.OperationID{"members": permissions.OrgMembersRead, "service accounts": permissions.ServiceAccountsRead} {
		s.Run(name, func() {
			_, caller := s.service.Seeder.EnsureAccount(context.Background(), s.T())
			definition := app.RoleDefinition{OrgID: s.testOrg.ID, Title: "Acme scoped access", Description: "Test target-specific account access",
				Permissions: []permissions.PermissionRef{operation.Ref()}, Scopes: []permissions.ResourceKind{permissions.KindOrg}}
			require.NoError(s.T(), s.service.DB.WithContext(s.ctx).Create(&definition).Error)
			require.NoError(s.T(), s.service.DB.WithContext(s.ctx).Create(&app.RoleBinding{
				OrgID: s.testOrg.ID, PrincipalType: app.BindingPrincipalAccount, PrincipalID: caller.ID, RoleID: definition.ID,
				ScopeKind: permissions.KindOrg, ScopeID: s.testOrg.ID, Source: app.BindingSourceCustomer}).Error)
			s.useBearerAccount(caller)
			for _, target := range []*app.Account{member, svc} {
				rr := s.makeRequest(http.MethodGet, "/v1/accounts/"+target.ID+"/bindings", nil)
				want := http.StatusForbidden
				if (operation == permissions.ServiceAccountsRead) == (target.AccountType == app.AccountTypeService) {
					want = http.StatusOK
				}
				require.Equal(s.T(), want, rr.Code, rr.Body.String())
			}
		})
	}
}

func (s *AccountsServiceTestSuite) TestNativeBindingsRetainInvalidDefinitions() {
	for name, column := range map[string]string{"retired": "deleted_at", "object permissions": "permissions", "object scopes": "scopes"} {
		s.Run(name, func() {
			s.makeOrgAdmin()
			_, member := s.service.Seeder.EnsureAccount(context.Background(), s.T())
			definition := app.RoleDefinition{OrgID: s.testOrg.ID, Title: "Acme retired role", Description: "Retired test definition",
				Permissions: []permissions.PermissionRef{permissions.OrgMembersRead.Ref()}, Scopes: []permissions.ResourceKind{permissions.KindOrg}}
			require.NoError(s.T(), s.service.DB.WithContext(s.ctx).Create(&definition).Error)
			binding := app.RoleBinding{OrgID: s.testOrg.ID, PrincipalType: app.BindingPrincipalAccount, PrincipalID: member.ID,
				RoleID: definition.ID, ScopeKind: permissions.KindOrg, ScopeID: s.testOrg.ID, Source: app.BindingSourceCustomer}
			require.NoError(s.T(), s.service.DB.WithContext(s.ctx).Create(&binding).Error)
			value := any(1)
			if column != "deleted_at" {
				value = gorm.Expr("'{}'::jsonb")
			}
			require.NoError(s.T(), s.service.DB.Model(&app.RoleDefinition{}).Where(app.RoleDefinition{ID: definition.ID}).UpdateColumn(column, value).Error)
			rr := s.makeRequest(http.MethodGet, "/v1/accounts/"+member.ID+"/bindings", nil)
			require.Equal(s.T(), http.StatusOK, rr.Code, rr.Body.String())
			var bindings []app.RoleBinding
			require.NoError(s.T(), json.Unmarshal(rr.Body.Bytes(), &bindings))
			require.Len(s.T(), bindings, 1)
			require.Equal(s.T(), binding.ID, bindings[0].ID)
			require.Nil(s.T(), bindings[0].Role)
			accounts := []app.Account{*member, *s.testAcc}
			require.NoError(s.T(), s.service.AccountsHelpers.HydrateAccountBindings(s.ctx, s.testOrg.ID, accounts))
			require.Len(s.T(), accounts[0].RoleBindings, 1)
			require.Empty(s.T(), accounts[0].Roles)
			require.Len(s.T(), accounts[1].Roles, 1)
			require.Equal(s.T(), app.RoleTypeOrgAdmin, accounts[1].Roles[0].RoleType)
			// A stale binding grants nothing, so revoking it is not a final revocation.
			revoked := s.makeRequest(http.MethodDelete, "/v1/accounts/"+member.ID+"/bindings/"+binding.ID, nil)
			require.Equal(s.T(), http.StatusNoContent, revoked.Code, revoked.Body.String())
			var count int64
			require.NoError(s.T(), s.service.DB.Model(&app.RoleBinding{}).Where(app.RoleBinding{ID: binding.ID}).Count(&count).Error)
			require.Zero(s.T(), count)
		})
	}
}

func (s *AccountsServiceTestSuite) TestNativeServiceAccountGrantContainment() {
	s.makeOrgAdmin()
	_, caller := s.service.Seeder.EnsureAccount(context.Background(), s.T())
	definition := app.RoleDefinition{OrgID: s.testOrg.ID, Title: "Acme account manager", Description: "Management without grant authority",
		Permissions: []permissions.PermissionRef{permissions.ServiceAccountCreate.Ref(), permissions.ServiceAccountRoleUpdate.Ref()}, Scopes: []permissions.ResourceKind{permissions.KindOrg}}
	require.NoError(s.T(), s.service.DB.WithContext(s.ctx).Create(&definition).Error)
	require.NoError(s.T(), s.service.DB.WithContext(s.ctx).Create(&app.RoleBinding{OrgID: s.testOrg.ID, PrincipalType: app.BindingPrincipalAccount,
		PrincipalID: caller.ID, RoleID: definition.ID, ScopeKind: permissions.KindOrg, ScopeID: s.testOrg.ID, Source: app.BindingSourceCustomer}).Error)
	target, err := s.service.AccountsService.acctClient.CreateOrgServiceAccount(s.ctx, s.testOrg.ID, domains.NewAccountID(), "acme", app.RoleTypeOrgReadOnly)
	require.NoError(s.T(), err)
	role, err := s.service.AccountsService.authzClient.StandardRole(s.ctx, s.testOrg.ID, roles.AppReader)
	require.NoError(s.T(), err)
	resource := s.service.Seeder.CreateApp(s.ctx, s.T())
	assignment := account.BindingAssignment{RoleID: role.ID, Scope: permissions.BindingScope{Kind: permissions.KindApp, ID: resource.ID}}
	s.useBearerAccount(caller)
	adminRole := string(app.RoleTypeOrgAdmin)
	for name, tc := range map[string]struct {
		method string
		path   string
		body   any
		status int
	}{
		"preset creation": {http.MethodPost, "/v1/service-accounts", CreateServiceAccountRequest{Name: "acme-denied", Role: &adminRole}, http.StatusForbidden},
		"preset mutation": {http.MethodPatch, "/v1/service-accounts/" + target.ID + "/role", UpdateServiceAccountRoleRequest{Role: "org_admin"}, http.StatusForbidden},
		"scoped creation": {http.MethodPost, "/v1/service-accounts", CreateServiceAccountRequest{Name: "acme-denied", Bindings: []account.BindingAssignment{assignment}}, http.StatusForbidden},
		"scoped grant":    {http.MethodPost, "/v1/accounts/" + target.ID + "/bindings", assignment, http.StatusForbidden},
	} {
		s.Run(name, func() {
			before := s.countServiceAccounts()
			rr := s.makeRequest(tc.method, tc.path, tc.body)
			require.Equal(s.T(), tc.status, rr.Code, rr.Body.String())
			require.Equal(s.T(), before, s.countServiceAccounts())
			loaded, err := s.service.AccountsHelpers.GetOrgServiceAccount(s.ctx, s.testOrg.ID, target.ID)
			require.NoError(s.T(), err)
			require.Len(s.T(), loaded.RoleBindings, 1)
			require.Equal(s.T(), app.RoleTypeOrgReadOnly, loaded.Roles[0].RoleType)
		})
	}
}

func (s *AccountsServiceTestSuite) TestNativeBindingRevocationCapabilities() {
	s.makeOrgAdmin()
	for name, tc := range map[string]struct {
		operation permissions.OperationID
		service   bool
		status    int
		last      bool
		stale     bool
	}{
		"member manager on member":   {permissions.OrgMemberRoleUpdate, false, http.StatusNoContent, false, false},
		"member manager on service":  {permissions.OrgMemberRoleUpdate, true, http.StatusForbidden, false, false},
		"service manager on service": {permissions.ServiceAccountRoleUpdate, true, http.StatusNoContent, false, false},
		"service manager on member":  {permissions.ServiceAccountRoleUpdate, false, http.StatusForbidden, false, false},
		"reader cannot revoke":       {permissions.OrgMembersRead, false, http.StatusForbidden, false, false},
		"last member binding":        {permissions.OrgMemberRoleUpdate, false, http.StatusBadRequest, true, false},
		"last service binding":       {permissions.ServiceAccountRoleUpdate, true, http.StatusBadRequest, true, false},
		"last beside stale binding":  {permissions.ServiceAccountRoleUpdate, true, http.StatusBadRequest, true, true},
	} {
		s.Run(name, func() {
			t := s.T()
			caller := s.service.Seeder.CreateAccount(s.ctx, t)
			definition := app.RoleDefinition{OrgID: s.testOrg.ID, Title: "Acme assignment manager", Description: "One management capability",
				Permissions: []permissions.PermissionRef{tc.operation.Ref()}, Scopes: []permissions.ResourceKind{permissions.KindOrg}}
			require.NoError(t, s.service.DB.WithContext(s.ctx).Create(&definition).Error)
			require.NoError(t, s.service.DB.WithContext(s.ctx).Create(&app.RoleBinding{OrgID: s.testOrg.ID,
				PrincipalType: app.BindingPrincipalAccount, PrincipalID: caller.ID, RoleID: definition.ID,
				ScopeKind: permissions.KindOrg, ScopeID: s.testOrg.ID, Source: app.BindingSourceCustomer}).Error)
			var target *app.Account
			if tc.service {
				target = s.service.Seeder.CreateServiceAccount(s.ctx, t, domains.NewAccountID())
			} else {
				target = s.service.Seeder.CreateAccount(s.ctx, t)
			}
			require.NoError(t, s.service.AccountsService.acctClient.AddOrgRole(s.ctx, s.testOrg.ID, target.ID, app.RoleTypeOrgReadOnly))
			var binding app.RoleBinding
			require.NoError(t, s.service.DB.Where(app.RoleBinding{OrgID: s.testOrg.ID, PrincipalID: target.ID}).Take(&binding).Error)
			if tc.stale {
				reader, err := s.service.AccountsService.authzClient.StandardRole(s.ctx, s.testOrg.ID, roles.AppReader)
				require.NoError(t, err)
				deleted := s.service.Seeder.CreateApp(s.ctx, t)
				require.NoError(t, s.service.DB.WithContext(s.ctx).Create(&app.RoleBinding{OrgID: s.testOrg.ID,
					PrincipalType: app.BindingPrincipalAccount, PrincipalID: target.ID, RoleID: reader.ID,
					ScopeKind: permissions.KindApp, ScopeID: deleted.ID, Source: app.BindingSourceCustomer}).Error)
				require.NoError(t, s.service.DB.WithContext(s.ctx).Delete(deleted).Error)
			}
			if tc.last && !tc.service {
				foreign := s.service.Seeder.CreateOrg(s.ctx, t)
				require.NoError(t, s.service.AccountsService.authzClient.EnsureStandardRoles(s.ctx, foreign.ID))
				require.NoError(t, s.service.AccountsService.acctClient.AddOrgRole(s.ctx, foreign.ID, target.ID, app.RoleTypeOrgReadOnly))
			}
			if !tc.last {
				reader, err := s.service.AccountsService.authzClient.StandardRole(s.ctx, s.testOrg.ID, roles.AppReader)
				require.NoError(t, err)
				require.NoError(t, s.service.DB.WithContext(s.ctx).Create(&app.RoleBinding{OrgID: s.testOrg.ID,
					PrincipalType: app.BindingPrincipalAccount, PrincipalID: target.ID, RoleID: reader.ID,
					ScopeKind: permissions.KindOrg, ScopeID: s.testOrg.ID, Source: app.BindingSourceCustomer}).Error)
			}
			s.useBearerAccount(caller)
			rr := s.makeRequest(http.MethodDelete, "/v1/accounts/"+target.ID+"/bindings/"+binding.ID, nil)
			require.Equal(t, tc.status, rr.Code, rr.Body.String())
			if tc.last {
				require.Contains(t, rr.Body.String(), "cannot revoke the last binding")
			}
			var remaining int64
			require.NoError(t, s.service.DB.Model(&app.RoleBinding{}).Where(app.RoleBinding{ID: binding.ID}).Count(&remaining).Error)
			if tc.status == http.StatusNoContent {
				require.Zero(t, remaining)
			} else {
				require.EqualValues(t, 1, remaining)
			}
			require.NoError(t, s.service.DB.Where(app.Account{ID: target.ID}).Take(&app.Account{}).Error)
		})
	}
}

func (s *AccountsServiceTestSuite) TestNativeBindingForeignAccountsAreNotFound() {
	s.makeOrgAdmin()
	foreign := s.service.Seeder.CreateOrg(s.ctx, s.T())
	require.NoError(s.T(), s.service.AccountsService.authzClient.EnsureStandardRoles(s.ctx, foreign.ID))
	foreignBinding := func(account *app.Account) string {
		require.NoError(s.T(), s.service.AccountsService.acctClient.AddOrgRole(s.ctx, foreign.ID, account.ID, app.RoleTypeOrgReadOnly))
		var binding app.RoleBinding
		require.NoError(s.T(), s.service.DB.Where(app.RoleBinding{OrgID: foreign.ID, PrincipalID: account.ID}).Take(&binding).Error)
		return "/v1/accounts/" + account.ID + "/bindings/" + binding.ID
	}
	servicePath := foreignBinding(s.service.Seeder.CreateServiceAccount(s.ctx, s.T(), domains.NewAccountID()))
	humanPath := foreignBinding(s.service.Seeder.CreateAccount(s.ctx, s.T()))
	for name, tc := range map[string]struct {
		operation permissions.OperationID
		method    string
		path      string
	}{
		"member manager revokes foreign service binding": {permissions.OrgMemberRoleUpdate, http.MethodDelete, servicePath},
		"member manager revokes foreign human binding":   {permissions.OrgMemberRoleUpdate, http.MethodDelete, humanPath},
		"service manager revokes foreign human binding":  {permissions.ServiceAccountRoleUpdate, http.MethodDelete, humanPath},
		"member reader lists foreign service bindings":   {permissions.OrgMembersRead, http.MethodGet, path.Dir(servicePath)},
		"service reader lists foreign human bindings":    {permissions.ServiceAccountsRead, http.MethodGet, path.Dir(humanPath)},
		"member manager revokes missing account":         {permissions.OrgMemberRoleUpdate, http.MethodDelete, "/v1/accounts/acc00000000000000000000000/bindings/rbd00000000000000000000000"},
	} {
		s.Run(name, func() {
			t := s.T()
			caller := s.service.Seeder.CreateAccount(s.ctx, t)
			definition := app.RoleDefinition{OrgID: s.testOrg.ID, Title: "Acme assignment manager", Description: "One management capability",
				Permissions: []permissions.PermissionRef{tc.operation.Ref()}, Scopes: []permissions.ResourceKind{permissions.KindOrg}}
			require.NoError(t, s.service.DB.WithContext(s.ctx).Create(&definition).Error)
			require.NoError(t, s.service.DB.WithContext(s.ctx).Create(&app.RoleBinding{OrgID: s.testOrg.ID,
				PrincipalType: app.BindingPrincipalAccount, PrincipalID: caller.ID, RoleID: definition.ID,
				ScopeKind: permissions.KindOrg, ScopeID: s.testOrg.ID, Source: app.BindingSourceCustomer}).Error)
			s.useBearerAccount(caller)
			rr := s.makeRequest(tc.method, tc.path, nil)
			require.Equal(t, http.StatusNotFound, rr.Code, rr.Body.String())
		})
	}
}

func (s *AccountsServiceTestSuite) TestAccountAccessHTTP() {
	t := s.T()
	s.makeOrgAdmin()
	s.useBearerAccount(s.testAcc)
	target := s.service.Seeder.CreateAccount(s.ctx, t)
	client := s.service.AccountsService.acctClient
	require.NoError(t, client.AddOrgRole(s.ctx, s.testOrg.ID, target.ID, app.RoleTypeOrgReadOnly))
	url := "/v1/accounts/" + target.ID + "/access"
	get := s.makeRequest(http.MethodGet, url, nil)
	require.Equal(t, http.StatusOK, get.Code, get.Body.String())
	var snapshot account.AccountAccess
	require.NoError(t, json.Unmarshal(get.Body.Bytes(), &snapshot))
	require.Equal(t, snapshot.ETag(), get.Header().Get("ETag"))
	require.Equal(t, "no-store", get.Header().Get("Cache-Control"))
	put := func(etag string, request account.SetAccountAccessRequest) *httptest.ResponseRecorder {
		body, err := json.Marshal(request)
		require.NoError(t, err)
		req := httptest.NewRequest(http.MethodPut, url, bytes.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+s.bearer)
		req.Header.Set("X-Nuon-Org-ID", s.testOrg.ID)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("If-Match", etag)
		recorder := httptest.NewRecorder()
		s.router.ServeHTTP(recorder, req)
		return recorder
	}
	request := account.SetAccountAccessRequest{CatalogRevision: snapshot.CatalogRevision, Bindings: []account.AccessAssignment{{BindingID: snapshot.Bindings[0].ID}}}
	for name, tc := range map[string]struct {
		etag   string
		status int
		code   string
	}{
		"missing":  {"", http.StatusPreconditionRequired, "access_precondition_required"},
		"stale":    {`"old"`, http.StatusPreconditionFailed, "access_changed"},
		"wildcard": {"*", http.StatusBadRequest, "concrete_access_precondition_required"},
	} {
		s.Run(name, func() {
			rr := put(tc.etag, request)
			require.Equal(s.T(), tc.status, rr.Code, rr.Body.String())
			var failure map[string]any
			require.NoError(s.T(), json.Unmarshal(rr.Body.Bytes(), &failure))
			require.Equal(s.T(), tc.code, failure["code"])
			require.NotEmpty(s.T(), failure["description"])
		})
	}
	missingBindings := put(snapshot.ETag(), account.SetAccountAccessRequest{CatalogRevision: snapshot.CatalogRevision})
	require.Equal(t, http.StatusBadRequest, missingBindings.Code, missingBindings.Body.String())
	require.Contains(t, missingBindings.Body.String(), "bindings_required")
	saved := put(snapshot.ETag(), request)
	require.Equal(t, http.StatusOK, saved.Code, saved.Body.String())
	require.Equal(t, get.Header().Get("ETag"), saved.Header().Get("ETag"))
	require.JSONEq(t, get.Body.String(), saved.Body.String())
	discovery := s.makeRequest(http.MethodGet, "/v1/role-definitions", nil)
	require.Equal(t, http.StatusOK, discovery.Code, discovery.Body.String())
	require.Equal(t, snapshot.CatalogRevision, discovery.Header().Get("X-Nuon-Role-Catalog-Revision"))
	var definitions []authz.RoleDefinitionView
	require.NoError(t, json.Unmarshal(discovery.Body.Bytes(), &definitions))
	for _, definition := range definitions {
		require.Equal(t, snapshot.CatalogRevision, definition.Assignment.CatalogRevision)
		if definition.SystemKey != nil && *definition.SystemKey == roles.AppEditor {
			require.True(t, definition.Assignment.Eligible)
			require.Contains(t, definition.Assignment.Operations, permissions.AppAutomationManage)
			require.Equal(t, []permissions.ResourceKind{permissions.KindOrg, permissions.KindApp}, definition.Assignment.SupportedScopes)
		}
	}
	service, err := client.CreateOrgServiceAccount(s.ctx, s.testOrg.ID, domains.NewAccountID(), "Acme automation", app.RoleTypeOrgReadOnly)
	require.NoError(t, err)
	detail := s.makeRequest(http.MethodGet, "/v1/service-accounts/"+service.ID, nil)
	require.Equal(t, http.StatusOK, detail.Code, detail.Body.String())
	var principal ServiceAccount
	require.NoError(t, json.Unmarshal(detail.Body.Bytes(), &principal))
	require.Equal(t, service.ID, principal.ID)
	require.False(t, principal.SystemAccount)
	require.Len(t, principal.RoleBindings, 1)
	serviceReader := s.service.Seeder.CreateAccount(s.ctx, t)
	definition := app.RoleDefinition{OrgID: s.testOrg.ID, Title: "Acme service account reader", Description: "Service account inventory only",
		Permissions: []permissions.PermissionRef{permissions.ServiceAccountsRead.Ref()}, Scopes: []permissions.ResourceKind{permissions.KindOrg}}
	require.NoError(t, s.service.DB.WithContext(s.ctx).Create(&definition).Error)
	require.NoError(t, s.service.DB.WithContext(s.ctx).Create(&app.RoleBinding{OrgID: s.testOrg.ID, PrincipalType: app.BindingPrincipalAccount,
		PrincipalID: serviceReader.ID, RoleID: definition.ID, ScopeKind: permissions.KindOrg, ScopeID: s.testOrg.ID, Source: app.BindingSourceCustomer}).Error)
	s.useBearerAccount(serviceReader)
	member := s.makeRequest(http.MethodGet, "/v1/service-accounts/"+target.ID, nil)
	require.Equal(t, http.StatusNotFound, member.Code, member.Body.String())
	serviceManager := s.service.Seeder.CreateAccount(s.ctx, t)
	managerRole := app.RoleDefinition{OrgID: s.testOrg.ID, Title: "Acme service account manager", Description: "Service account access only",
		Permissions: []permissions.PermissionRef{permissions.ServiceAccountRoleUpdate.Ref()}, Scopes: []permissions.ResourceKind{permissions.KindOrg}}
	require.NoError(t, s.service.DB.WithContext(s.ctx).Create(&managerRole).Error)
	require.NoError(t, s.service.DB.WithContext(s.ctx).Create(&app.RoleBinding{OrgID: s.testOrg.ID, PrincipalType: app.BindingPrincipalAccount,
		PrincipalID: serviceManager.ID, RoleID: managerRole.ID, ScopeKind: permissions.KindOrg, ScopeID: s.testOrg.ID, Source: app.BindingSourceCustomer}).Error)
	s.useBearerAccount(serviceManager)
	wrongType := put(`"stale"`, request)
	require.Equal(t, http.StatusForbidden, wrongType.Code, wrongType.Body.String())
	var wrongTypeFailure account.AccessErrorResponse
	require.NoError(t, json.Unmarshal(wrongType.Body.Bytes(), &wrongTypeFailure))
	require.Equal(t, "missing_management_permission", wrongTypeFailure.Code)
	require.Equal(t, permissions.OrgMemberRoleUpdate, wrongTypeFailure.RequiredPermission)
	scope := stderr.TargetReference{Kind: "org", ID: s.testOrg.ID}
	memberCheck := stderr.RequirementExpression{Kind: "check", Operation: string(permissions.OrgMemberRoleUpdate), Target: &scope}
	adminHint := []stderr.SuggestedBinding{{RoleKey: string(roles.OrgAdmin), Scope: scope}}
	require.Equal(t, &stderr.AuthorizationDetails{Requirement: &memberCheck, SuggestedBindings: adminHint}, wrongTypeFailure.Authorization)
	s.useBearerAccount(serviceReader)
	detail = s.makeRequest(http.MethodGet, "/v1/service-accounts/"+service.ID, nil)
	require.Equal(t, http.StatusOK, detail.Code, detail.Body.String())
	reader := s.service.Seeder.CreateAccount(s.ctx, t)
	require.NoError(t, client.AddOrgRole(s.ctx, s.testOrg.ID, reader.ID, app.RoleTypeOrgReadOnly))
	s.useBearerAccount(reader)
	readOnly := s.makeRequest(http.MethodGet, url, nil)
	require.Equal(t, http.StatusOK, readOnly.Code, readOnly.Body.String())
	require.NoError(t, json.Unmarshal(readOnly.Body.Bytes(), &snapshot))
	require.False(t, snapshot.Manage.Allowed)
	require.Equal(t, "missing_management_permission", snapshot.Manage.Reason)
	denied := put(`"stale"`, request)
	require.Equal(t, http.StatusForbidden, denied.Code, denied.Body.String())
	var failure stderr.ErrResponse
	require.NoError(t, json.Unmarshal(denied.Body.Bytes(), &failure))
	require.Equal(t, "missing_permission", failure.Code)
	require.Equal(t, &stderr.AuthorizationDetails{Requirement: &stderr.RequirementExpression{Kind: "any_of", Requirements: []stderr.RequirementExpression{
		memberCheck, {Kind: "check", Operation: string(permissions.ServiceAccountRoleUpdate), Target: &scope},
	}}, SuggestedBindings: adminHint}, failure.Authorization)
	discovery = s.makeRequest(http.MethodGet, "/v1/role-definitions", nil)
	require.Equal(t, http.StatusOK, discovery.Code, discovery.Body.String())
	require.NoError(t, json.Unmarshal(discovery.Body.Bytes(), &definitions))
	for _, definition := range definitions {
		if definition.SystemKey != nil && *definition.SystemKey == roles.AppEditor {
			require.False(t, definition.Assignment.Eligible)
			require.Equal(t, "insufficient_grant_authority", definition.Assignment.Reason)
		}
	}
	admin, err := s.service.AccountsService.authzClient.StandardRole(s.ctx, s.testOrg.ID, roles.OrgAdmin)
	require.NoError(t, err)
	update := s.service.DB.Model(admin).UpdateColumn("permissions", gorm.Expr(`'["org.members.read"]'::jsonb`))
	require.NoError(t, update.Error)
	require.EqualValues(t, 1, update.RowsAffected)
	denied = put(`"stale"`, request)
	require.Equal(t, http.StatusForbidden, denied.Code, denied.Body.String())
	var changed stderr.ErrResponse
	require.NoError(t, json.Unmarshal(denied.Body.Bytes(), &changed))
	failure.Authorization.SuggestedBindings = nil
	require.Equal(t, failure, changed)
}

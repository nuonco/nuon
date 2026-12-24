package account_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/pkg/generics"
	"github.com/nuonco/nuon/pkg/shortid/domains"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/account"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/roles"
)

func (s *DeleteServiceAccountTestSuite) standardRoleIDs(ctx context.Context, orgID string) map[roles.Key]string {
	client := authz.New(authz.Params{DB: s.deps.DB})
	require.NoError(s.T(), client.EnsureStandardRoles(ctx, orgID))
	var definitions []app.RoleDefinition
	require.NoError(s.T(), s.deps.DB.Where(app.RoleDefinition{OrgID: orgID}).Find(&definitions).Error)
	ids := make(map[roles.Key]string, len(definitions))
	for _, definition := range definitions {
		if definition.SystemKey != nil {
			ids[*definition.SystemKey] = definition.ID
		}
	}
	return ids
}

func (s *DeleteServiceAccountTestSuite) TestAccountLookupsUseNativeMembership() {
	t := s.T()
	ctx, _ := s.deps.Seeder.EnsureAccount(context.Background(), t)
	ctx, org := s.deps.Seeder.EnsureOrg(ctx, t)
	member := s.deps.Seeder.CreateAccount(ctx, t)
	s.standardRoleIDs(ctx, org.ID)
	require.NoError(t, s.deps.Client.AddOrgRole(ctx, org.ID, member.ID, app.RoleTypeOrgReadOnly))
	db := s.deps.DB.WithContext(ctx)
	legacy := app.Role{OrgID: generics.NewNullString(org.ID), RoleType: app.RoleTypeOrgAdmin, Version: app.RoleVersionV3}
	require.NoError(t, db.Create(&legacy).Error)
	require.NoError(t, db.Create(&app.AccountRole{OrgID: legacy.OrgID, AccountID: member.ID, RoleID: legacy.ID}).Error)
	require.NoError(t, db.Session(&gorm.Session{SkipHooks: true}).Create(&app.Policy{
		ID: domains.NewAccountPolicyID(), RoleID: legacy.ID, OrgID: legacy.OrgID, CreatedByID: member.ID, Document: []byte(`{"invalid":true}`),
	}).Error)
	for _, revoked := range []bool{false, true} {
		if revoked {
			require.NoError(t, db.Where(app.RoleBinding{PrincipalID: member.ID}).Delete(&app.RoleBinding{}).Error)
		}
		for name, lookup := range map[string]func() (*app.Account, error){
			"fetch":   func() (*app.Account, error) { return s.deps.Client.FetchAccount(ctx, member.ID) },
			"native":  func() (*app.Account, error) { return s.deps.Client.FetchNativeAccount(ctx, member.ID) },
			"email":   func() (*app.Account, error) { return s.deps.Client.FindAccount(ctx, strings.ToUpper(member.Email)) },
			"subject": func() (*app.Account, error) { return s.deps.Client.FindAccount(ctx, member.Subject) },
			"id":      func() (*app.Account, error) { return s.deps.Client.FindAccount(ctx, member.ID) },
		} {
			s.Run(fmt.Sprintf("%s/revoked=%t", name, revoked), func() {
				got, err := lookup()
				require.NoError(s.T(), err)
				require.Equal(s.T(), member.ID, got.ID)
				require.Empty(s.T(), got.Roles)
				require.Empty(s.T(), got.AllPermissions)
				if revoked {
					require.Empty(s.T(), got.OrgIDs)
				} else {
					require.Equal(s.T(), []string{org.ID}, got.OrgIDs)
				}
			})
		}
	}
}

func (s *DeleteServiceAccountTestSuite) TestRemoveIncompatibleBinding() {
	for name, tc := range map[string]struct {
		action            string
		invalidPermission bool
		retired           bool
		missing           bool
		malformedColumn   string
	}{
		"revoke and replay":            {action: "revoke"},
		"replace":                      {action: "replace"},
		"remove membership":            {action: "remove"},
		"revoke malformed permissions": {action: "revoke", invalidPermission: true},
		"replace retired role":         {action: "replace", retired: true},
		"remove retired membership":    {action: "remove", retired: true},
		"replace missing role":         {action: "replace", missing: true},
		"remove missing membership":    {action: "remove", missing: true},
		"revoke object permissions":    {action: "revoke", malformedColumn: "permissions"},
		"replace object scopes":        {action: "replace", malformedColumn: "scopes"},
	} {
		s.Run(name, func() {
			t := s.T()
			ctx, admin := s.deps.Seeder.EnsureAccount(context.Background(), t)
			ctx, org := s.deps.Seeder.EnsureOrg(ctx, t)
			ids := s.standardRoleIDs(ctx, org.ID)
			db := s.deps.DB.WithContext(ctx)
			client := authz.New(authz.Params{DB: s.deps.DB})
			require.NoError(t, s.deps.Client.AddOrgRole(ctx, org.ID, admin.ID, app.RoleTypeOrgAdmin))
			member := s.deps.Seeder.CreateAccount(ctx, t)
			require.NoError(t, s.deps.Client.AddOrgRole(ctx, org.ID, member.ID, app.RoleTypeOrgReadOnly))
			a := s.deps.Seeder.CreateApp(ctx, t)
			assignment := account.BindingAssignment{RoleID: ids[roles.AppReader], Scope: permissions.BindingScope{Kind: permissions.KindApp, ID: a.ID}}
			binding, err := s.deps.Client.GrantBinding(ctx, org.ID, member.ID, assignment)
			require.NoError(t, err)
			definition, err := client.StandardRole(ctx, org.ID, roles.AppReader)
			require.NoError(t, err)
			definition.Scopes = []permissions.ResourceKind{permissions.KindOrg}
			if tc.invalidPermission {
				definition.Permissions = []permissions.PermissionRef{permissions.OperationID("unknown.operation").Ref()}
			}
			require.NoError(t, db.Session(&gorm.Session{SkipHooks: true}).Model(definition).Select("scopes", "permissions").Updates(definition).Error)
			if tc.malformedColumn != "" {
				require.NoError(t, db.Model(definition).UpdateColumn(tc.malformedColumn, gorm.Expr("'{}'::jsonb")).Error)
			}
			if tc.retired {
				require.NoError(t, db.Model(definition).UpdateColumn("deleted_at", time.Now().Unix()).Error)
			}
			if tc.missing {
				require.NoError(t, db.Model(binding).UpdateColumn("role_id", domains.NewRoleID()).Error)
				assignment.RoleID = binding.RoleID
			}
			grants, err := client.LoadBindingGrants(ctx, org.ID, member.ID)
			require.NoError(t, err)
			require.Len(t, grants, 1)
			_, err = s.deps.Client.GrantBinding(ctx, org.ID, member.ID, assignment)
			require.Error(t, err)
			switch tc.action {
			case "revoke":
				for range 2 {
					require.NoError(t, s.deps.Client.RevokeBinding(ctx, org.ID, member.ID, binding.ID))
				}
			case "replace":
				assignment.RoleID = ids[roles.OrgReader]
				assignment.Scope = permissions.BindingScope{Kind: permissions.KindOrg, ID: org.ID}
				replacement, err := s.deps.Client.ReplaceBinding(ctx, org.ID, member.ID, binding.ID, assignment)
				require.NoError(t, err)
				require.NotEqual(t, binding.ID, replacement.ID)
			case "remove":
				require.NoError(t, s.deps.Client.RemoveOrgAccess(ctx, org.ID, member.ID, false))
			}
			var removed app.RoleBinding
			require.NoError(t, db.Unscoped().Where(app.RoleBinding{ID: binding.ID}).Take(&removed).Error)
			require.NotZero(t, removed.DeletedAt)
			grants, err = client.LoadBindingGrants(ctx, org.ID, member.ID)
			require.NoError(t, err)
			if tc.action == "remove" {
				require.Empty(t, grants)
			} else {
				catalog, err := permissions.DefaultCatalog()
				require.NoError(t, err)
				require.True(t, catalog.Match(permissions.Check{Operation: permissions.OrgReadOp, Grants: grants,
					Target: permissions.Target{ResolvedTarget: permissions.ResolvedTarget{Scope: permissions.Scope{Kind: permissions.KindOrg, OrgID: org.ID, ID: org.ID}}}}).Matched)
			}
		})
	}
}

func (s *DeleteServiceAccountTestSuite) TestNativeCustomerBindings() {
	t := s.T()
	ctx, admin := s.deps.Seeder.EnsureAccount(context.Background(), t)
	ctx, org := s.deps.Seeder.EnsureOrg(ctx, t)
	ids := s.standardRoleIDs(ctx, org.ID)
	db := s.deps.DB.WithContext(ctx)
	require.NoError(t, db.Create(&app.RoleBinding{OrgID: org.ID, PrincipalType: app.BindingPrincipalAccount, PrincipalID: admin.ID,
		RoleID: ids[roles.OrgAdmin], ScopeKind: permissions.KindOrg, ScopeID: org.ID, Source: app.BindingSourceBackfill}).Error)
	a, b := s.deps.Seeder.CreateApp(ctx, t), s.deps.Seeder.CreateApp(ctx, t)
	readA := account.BindingAssignment{RoleID: ids[roles.AppReader], Scope: permissions.BindingScope{Kind: permissions.KindApp, ID: a.ID}}
	readB := account.BindingAssignment{RoleID: ids[roles.AppReader], Scope: permissions.BindingScope{Kind: permissions.KindApp, ID: b.ID}}
	staleApp := s.deps.Seeder.CreateApp(ctx, t)
	require.NoError(t, db.Create(&app.RoleBinding{OrgID: org.ID, PrincipalType: app.BindingPrincipalAccount, PrincipalID: admin.ID,
		RoleID: ids[roles.AppReader], ScopeKind: permissions.KindApp, ScopeID: staleApp.ID, Source: app.BindingSourceCustomer}).Error)
	require.NoError(t, db.Delete(staleApp).Error)
	acct, err := s.deps.Client.CreateScopedServiceAccount(ctx, org.ID, domains.NewAccountID(), "acme scoped reader", []account.BindingAssignment{readA})
	require.NoError(t, err)
	var legacy int64
	require.NoError(t, db.Model(&app.AccountRole{}).Where(app.AccountRole{AccountID: acct.ID}).Count(&legacy).Error)
	require.Zero(t, legacy)
	var bindings []app.RoleBinding
	require.NoError(t, db.Where(app.RoleBinding{PrincipalID: acct.ID}).Find(&bindings).Error)
	require.Len(t, bindings, 1)
	require.Equal(t, a.ID, bindings[0].ScopeID)
	require.Equal(t, admin.ID, bindings[0].CreatedByID)
	first, err := s.deps.Client.GrantBinding(ctx, org.ID, acct.ID, readA)
	require.NoError(t, err)
	require.Equal(t, bindings[0].ID, first.ID)

	results := make(chan *app.RoleBinding, 2)
	errors := make(chan error, 2)
	for range 2 {
		go func() {
			binding, err := s.deps.Client.GrantBinding(ctx, org.ID, acct.ID, readB)
			results <- binding
			errors <- err
		}()
	}
	for range 2 {
		require.NoError(t, <-errors)
	}
	second, duplicate := <-results, <-results
	require.Equal(t, second.ID, duplicate.ID)
	unchanged, err := s.deps.Client.ReplaceBinding(ctx, org.ID, acct.ID, first.ID, readA)
	require.NoError(t, err)
	require.Equal(t, first.ID, unchanged.ID)
	invalid := account.BindingAssignment{RoleID: ids[roles.Runner], Scope: permissions.BindingScope{Kind: permissions.KindRunner, ID: domains.NewRunnerID()}}
	rejected, err := s.deps.Client.ReplaceBinding(ctx, org.ID, acct.ID, first.ID, invalid)
	require.Error(t, err)
	require.Nil(t, rejected)
	var stillLive app.RoleBinding
	require.NoError(t, db.Where(app.RoleBinding{ID: first.ID}).Take(&stillLive).Error)
	replacement, err := s.deps.Client.ReplaceBinding(ctx, org.ID, acct.ID, first.ID,
		account.BindingAssignment{RoleID: ids[roles.InstallReader], Scope: readA.Scope})
	require.NoError(t, err)
	require.NotEqual(t, first.ID, replacement.ID)
	require.NoError(t, db.Unscoped().Where(app.RoleBinding{ID: first.ID}).Take(&stillLive).Error)
	require.NotZero(t, stillLive.DeletedAt)
	require.NoError(t, db.Where(app.RoleBinding{ID: second.ID}).Take(&app.RoleBinding{}).Error)

	catalog, err := permissions.DefaultCatalog()
	require.NoError(t, err)
	authorizer := authz.New(authz.Params{DB: s.deps.DB})
	grants, err := authorizer.LoadBindingGrants(ctx, org.ID, acct.ID)
	require.NoError(t, err)
	for name, tc := range map[string]struct {
		operation permissions.OperationID
		target    permissions.ResolvedTarget
		allowed   bool
	}{
		"app binding reads org context": {permissions.OrgReadOp, permissions.ResolvedTarget{Scope: permissions.Scope{Kind: permissions.KindOrg, OrgID: org.ID, ID: org.ID}}, true},
		"replaced app read":             {permissions.AppReadOp, permissions.ResolvedTarget{Scope: permissions.Scope{Kind: permissions.KindApp, OrgID: org.ID, ID: a.ID}, AppID: a.ID}, false},
		"unrelated app read":            {permissions.AppReadOp, permissions.ResolvedTarget{Scope: permissions.Scope{Kind: permissions.KindApp, OrgID: org.ID, ID: b.ID}, AppID: b.ID}, true},
	} {
		t.Run(name, func(t *testing.T) {
			require.Equal(t, tc.allowed, catalog.Match(permissions.Check{Operation: tc.operation, Grants: grants, Target: permissions.Target{ResolvedTarget: tc.target}}).Matched)
		})
	}
	wildcard, err := s.deps.Client.GrantBinding(ctx, org.ID, acct.ID,
		account.BindingAssignment{RoleID: ids[roles.AppReader], Scope: permissions.BindingScope{Kind: permissions.KindApp, ID: "*"}})
	require.NoError(t, err)
	for range 2 {
		require.NoError(t, s.deps.Client.RevokeBinding(ctx, org.ID, acct.ID, second.ID))
	}
	grants, err = authorizer.LoadBindingGrants(ctx, org.ID, acct.ID)
	require.NoError(t, err)
	require.True(t, catalog.Match(permissions.Check{Operation: permissions.AppReadOp, Grants: grants,
		Target: permissions.Target{ResolvedTarget: permissions.ResolvedTarget{Scope: permissions.Scope{Kind: permissions.KindApp, OrgID: org.ID, ID: b.ID}, AppID: b.ID}}}).Matched)
	require.NoError(t, s.deps.Client.RevokeBinding(ctx, org.ID, acct.ID, wildcard.ID))
	regranted, err := s.deps.Client.GrantBinding(ctx, org.ID, acct.ID, readB)
	require.NoError(t, err)
	require.NotEqual(t, second.ID, regranted.ID)
	var old app.RoleBinding
	require.NoError(t, db.Unscoped().Where(app.RoleBinding{ID: second.ID}).Take(&old).Error)
	require.NotZero(t, old.DeletedAt)
	require.NoError(t, s.deps.Client.RevokeBinding(ctx, org.ID, acct.ID, replacement.ID))
	require.ErrorContains(t, s.deps.Client.RevokeBinding(ctx, org.ID, acct.ID, regranted.ID), "cannot revoke the last binding")
	require.NoError(t, db.Where(app.Account{ID: acct.ID}).Take(&app.Account{}).Error)
	grants, err = authorizer.LoadBindingGrants(ctx, org.ID, acct.ID)
	require.NoError(t, err)
	require.Len(t, grants, 1)
	require.NoError(t, s.deps.Client.RemoveCustomerOrgAccess(ctx, org.ID, acct.ID, true))
	grants, err = authorizer.LoadBindingGrants(ctx, org.ID, acct.ID)
	require.NoError(t, err)
	require.Empty(t, grants)
	human := s.deps.Seeder.CreateAccount(ctx, t)
	orgBinding := app.RoleBinding{OrgID: org.ID, PrincipalType: app.BindingPrincipalAccount, PrincipalID: human.ID,
		RoleID: ids[roles.OrgAdmin], ScopeKind: permissions.KindOrg, ScopeID: org.ID, Source: app.BindingSourceBackfill}
	require.NoError(t, db.Create(&orgBinding).Error)
	narrow, err := s.deps.Client.GrantBinding(ctx, org.ID, human.ID, readA)
	require.NoError(t, err)
	_, err = s.deps.Client.ReplaceBinding(ctx, org.ID, human.ID, orgBinding.ID,
		account.BindingAssignment{RoleID: ids[roles.OrgReader], Scope: permissions.BindingScope{Kind: permissions.KindOrg, ID: org.ID}})
	require.NoError(t, err)
	require.NoError(t, db.Where(app.RoleBinding{ID: narrow.ID}).Take(&app.RoleBinding{}).Error)
}

func (s *DeleteServiceAccountTestSuite) TestNativeBindingDenials() {
	for name, tc := range map[string]struct {
		callerRole roles.Key
		failure    string
	}{
		"legacy admin is not native authority":  {failure: "legacy"},
		"reader cannot assign":                  {callerRole: roles.OrgReader},
		"self modification":                     {callerRole: roles.OrgAdmin, failure: "self"},
		"nonmember":                             {callerRole: roles.OrgAdmin, failure: "nonmember"},
		"foreign scope":                         {callerRole: roles.OrgAdmin, failure: "foreign"},
		"foreign role definition":               {callerRole: roles.OrgAdmin, failure: "foreign-role"},
		"deleted scope":                         {callerRole: roles.OrgAdmin, failure: "deleted"},
		"system role":                           {callerRole: roles.OrgAdmin, failure: "system"},
		"system-managed principal":              {callerRole: roles.OrgAdmin, failure: "managed"},
		"system binding without ownership":      {callerRole: roles.OrgAdmin, failure: "system-binding"},
		"backfilled workload without ownership": {callerRole: roles.OrgAdmin, failure: "backfill-workload"},
		"wrong binding owner":                   {callerRole: roles.OrgAdmin, failure: "owner"},
		"foreign service account":               {callerRole: roles.OrgAdmin, failure: "tenant"},
	} {
		s.Run(name, func() {
			t := s.T()
			ctx, caller := s.deps.Seeder.EnsureAccount(context.Background(), t)
			ctx, org := s.deps.Seeder.EnsureOrg(ctx, t)
			ids := s.standardRoleIDs(ctx, org.ID)
			db := s.deps.DB.WithContext(ctx)
			if tc.callerRole != "" {
				require.NoError(t, db.Create(&app.RoleBinding{OrgID: org.ID, PrincipalType: app.BindingPrincipalAccount, PrincipalID: caller.ID,
					RoleID: ids[tc.callerRole], ScopeKind: permissions.KindOrg, ScopeID: org.ID, Source: app.BindingSourceBackfill}).Error)
			}
			target := s.deps.Seeder.CreateServiceAccount(ctx, t, domains.NewAccountID())
			member := app.RoleBinding{OrgID: org.ID, PrincipalType: app.BindingPrincipalAccount, PrincipalID: target.ID,
				RoleID: ids[roles.OrgReader], ScopeKind: permissions.KindOrg, ScopeID: org.ID, Source: app.BindingSourceBackfill}
			if tc.failure != "nonmember" {
				require.NoError(t, db.Create(&member).Error)
			}
			a := s.deps.Seeder.CreateApp(ctx, t)
			assignment := account.BindingAssignment{RoleID: ids[roles.AppReader], Scope: permissions.BindingScope{Kind: permissions.KindApp, ID: a.ID}}
			switch tc.failure {
			case "legacy":
				s.deps.Seeder.CreateLegacyOrgAdmin(ctx, t, org.ID, caller.ID)
			case "self":
				target = caller
			case "foreign":
				foreign := s.deps.Seeder.CreateOrg(ctx, t)
				require.NoError(t, db.Model(a).UpdateColumn("org_id", foreign.ID).Error)
			case "foreign-role":
				foreign := s.deps.Seeder.CreateOrg(ctx, t)
				assignment.RoleID = s.standardRoleIDs(ctx, foreign.ID)[roles.AppReader]
			case "deleted":
				require.NoError(t, db.Delete(a).Error)
			case "system":
				assignment = account.BindingAssignment{RoleID: ids[roles.Runner], Scope: permissions.BindingScope{Kind: permissions.KindRunner, ID: domains.NewRunnerID()}}
			case "managed":
				require.NoError(t, db.Create(&app.ManagedServiceAccount{AccountID: target.ID, OrgID: org.ID,
					OwnerType: "orgs", OwnerID: org.ID, Purpose: app.ManagedServiceAccountPurposeRunner, InstanceKey: domains.NewAccountID()}).Error)
			case "system-binding", "backfill-workload":
				source := app.BindingSourceSystem
				if tc.failure == "backfill-workload" {
					source = app.BindingSourceBackfill
				}
				require.NoError(t, db.Create(&app.RoleBinding{OrgID: org.ID, PrincipalType: app.BindingPrincipalAccount, PrincipalID: target.ID,
					RoleID: ids[roles.Runner], ScopeKind: permissions.KindRunner, ScopeID: domains.NewRunnerID(), Source: source}).Error)
			case "tenant":
				foreign := s.deps.Seeder.CreateOrg(ctx, t)
				foreignIDs := s.standardRoleIDs(ctx, foreign.ID)
				require.NoError(t, db.Create(&app.RoleBinding{OrgID: foreign.ID, PrincipalType: app.BindingPrincipalAccount, PrincipalID: target.ID,
					RoleID: foreignIDs[roles.OrgReader], ScopeKind: permissions.KindOrg, ScopeID: foreign.ID, Source: app.BindingSourceBackfill}).Error)
			}
			var before, after []app.RoleBinding
			require.NoError(t, db.Unscoped().Where(app.RoleBinding{OrgID: org.ID}).Order("id").Find(&before).Error)
			if tc.failure == "owner" {
				stranger := s.deps.Seeder.CreateAccount(ctx, t)
				require.Error(t, s.deps.Client.RevokeBinding(ctx, org.ID, stranger.ID, member.ID))
			} else {
				binding, err := s.deps.Client.GrantBinding(ctx, org.ID, target.ID, assignment)
				require.Error(t, err)
				require.Nil(t, binding)
				if tc.failure == "self" || tc.failure == "tenant" {
					var denied stderr.ErrAuthorization
					require.ErrorAs(t, err, &denied)
				}
			}
			require.NoError(t, db.Unscoped().Where(app.RoleBinding{OrgID: org.ID}).Order("id").Find(&after).Error)
			require.Equal(t, before, after)
		})
	}
}

func (s *DeleteServiceAccountTestSuite) TestScopedAccountCreationIsAtomic() {
	t := s.T()
	ctx, admin := s.deps.Seeder.EnsureAccount(context.Background(), t)
	ctx, org := s.deps.Seeder.EnsureOrg(ctx, t)
	ids := s.standardRoleIDs(ctx, org.ID)
	db := s.deps.DB.WithContext(ctx)
	require.NoError(t, db.Create(&app.RoleBinding{OrgID: org.ID, PrincipalType: app.BindingPrincipalAccount, PrincipalID: admin.ID,
		RoleID: ids[roles.OrgAdmin], ScopeKind: permissions.KindOrg, ScopeID: org.ID, Source: app.BindingSourceBackfill}).Error)
	a := s.deps.Seeder.CreateApp(ctx, t)
	subject := domains.NewAccountID()
	created, err := s.deps.Client.CreateScopedServiceAccount(ctx, org.ID, subject, "acme", []account.BindingAssignment{
		{RoleID: ids[roles.AppReader], Scope: permissions.BindingScope{Kind: permissions.KindApp, ID: a.ID}},
		{RoleID: ids[roles.Runner], Scope: permissions.BindingScope{Kind: permissions.KindRunner, ID: domains.NewRunnerID()}},
	})
	require.Error(t, err)
	require.Nil(t, created)
	var accounts, bindings int64
	require.NoError(t, db.Unscoped().Model(&app.Account{}).Where(app.Account{Subject: subject}).Count(&accounts).Error)
	require.Zero(t, accounts)
	require.NoError(t, db.Unscoped().Model(&app.RoleBinding{}).Where(app.RoleBinding{OrgID: org.ID}).Count(&bindings).Error)
	require.EqualValues(t, 1, bindings)
	var adminBinding app.RoleBinding
	require.NoError(t, db.Where(app.RoleBinding{OrgID: org.ID, PrincipalID: admin.ID}).Take(&adminBinding).Error)
	require.Error(t, s.deps.Client.RevokeBinding(ctx, org.ID, admin.ID, adminBinding.ID))
	require.NoError(t, db.Where(app.RoleBinding{ID: adminBinding.ID}).Take(&adminBinding).Error)
}

func (s *DeleteServiceAccountTestSuite) TestNativeMembershipLifecycle() {
	for name, tc := range map[string]struct{ service bool }{
		"human": {}, "service account": {service: true},
	} {
		s.Run(name, func() {
			t := s.T()
			ctx, admin := s.deps.Seeder.EnsureAccount(context.Background(), t)
			ctx, org := s.deps.Seeder.EnsureOrg(ctx, t)
			ids := s.standardRoleIDs(ctx, org.ID)
			db := s.deps.DB.WithContext(ctx)
			require.NoError(t, s.deps.Client.AddOrgRole(ctx, org.ID, admin.ID, app.RoleTypeOrgAdmin))
			member := s.deps.Seeder.CreateAccount(ctx, t)
			if tc.service {
				var err error
				member, err = s.deps.Client.CreateOrgServiceAccount(ctx, org.ID, domains.NewAccountID(), "acme", app.RoleTypeOrgAdmin)
				require.NoError(t, err)
			}
			for range 2 {
				require.NoError(t, s.deps.Client.AddOrgRole(ctx, org.ID, member.ID, app.RoleTypeOrgAdmin))
			}
			var original []app.RoleBinding
			require.NoError(t, db.Where(app.RoleBinding{PrincipalID: member.ID}).Find(&original).Error)
			require.Len(t, original, 1)
			a := s.deps.Seeder.CreateApp(ctx, t)
			narrow, err := s.deps.Client.GrantBinding(ctx, org.ID, member.ID, account.BindingAssignment{
				RoleID: ids[roles.AppReader], Scope: permissions.BindingScope{Kind: permissions.KindApp, ID: a.ID},
			})
			require.NoError(t, err)
			orgReader, err := s.deps.Client.GrantBinding(ctx, org.ID, member.ID, account.BindingAssignment{
				RoleID: ids[roles.AppReader], Scope: permissions.BindingScope{Kind: permissions.KindOrg, ID: org.ID},
			})
			require.NoError(t, err)
			require.NoError(t, db.Create(&app.RoleBinding{OrgID: org.ID, PrincipalType: app.BindingPrincipalAccount, PrincipalID: member.ID,
				RoleID: ids[roles.OrgAdmin], ScopeKind: permissions.KindOrg, ScopeID: "*", Source: app.BindingSourceBackfill}).Error)
			s.deps.Seeder.CreateLegacyOrgAdmin(ctx, t, org.ID, member.ID)
			var legacyBefore, legacyAfter []app.AccountRole
			require.NoError(t, db.Unscoped().Where(app.AccountRole{AccountID: member.ID}).Find(&legacyBefore).Error)
			if tc.service {
				reused, err := s.deps.Client.CreateOrgServiceAccount(ctx, org.ID, member.Subject, "acme", app.RoleTypeOrgAdmin)
				require.NoError(t, err)
				require.Equal(t, member.ID, reused.ID)
			}
			for range 2 {
				require.NoError(t, s.deps.Client.SetOrgRole(ctx, org.ID, member.ID, app.RoleTypeOrgReadOnly))
			}
			require.NoError(t, db.Where(app.RoleBinding{ID: narrow.ID}).Take(&app.RoleBinding{}).Error)
			require.NoError(t, db.Where(app.RoleBinding{ID: orgReader.ID}).Take(&app.RoleBinding{}).Error)
			var bindings []app.RoleBinding
			require.NoError(t, db.Where(app.RoleBinding{OrgID: org.ID, PrincipalID: member.ID, ScopeKind: permissions.KindOrg}).Find(&bindings).Error)
			require.Len(t, bindings, 2)
			require.ElementsMatch(t, []string{ids[roles.OrgReader], ids[roles.AppReader]}, []string{bindings[0].RoleID, bindings[1].RoleID})
			var old app.RoleBinding
			require.NoError(t, db.Unscoped().Where(app.RoleBinding{ID: original[0].ID}).Take(&old).Error)
			require.NotZero(t, old.DeletedAt)
			require.Error(t, s.deps.Client.SetOrgRole(ctx, org.ID, member.ID, app.RoleTypeRunner))
			require.NoError(t, db.Where(app.RoleBinding{ID: bindings[0].ID}).Take(&app.RoleBinding{}).Error)
			foreign := s.deps.Seeder.CreateOrg(ctx, t)
			s.standardRoleIDs(ctx, foreign.ID)
			err = s.deps.Client.AddOrgRole(ctx, foreign.ID, member.ID, app.RoleTypeOrgReadOnly)
			if tc.service {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}
			globalToken := s.deps.Seeder.CreateToken(ctx, t, member, time.Now().Add(time.Hour))
			orgToken, err := s.deps.Client.IssueStaticToken(ctx, account.StaticTokenRequest{
				AccountID: member.ID, OrgID: org.ID, CreatedByID: admin.ID, Duration: time.Hour,
			})
			require.NoError(t, err)
			for range 2 {
				require.NoError(t, s.deps.Client.RemoveOrgAccess(ctx, org.ID, member.ID, tc.service))
			}
			grants, err := authz.New(authz.Params{DB: s.deps.DB}).LoadBindingGrants(ctx, org.ID, member.ID)
			require.NoError(t, err)
			require.Empty(t, grants)
			var count int64
			require.NoError(t, db.Model(&app.Token{}).Where(app.Token{ID: orgToken.ID}).Count(&count).Error)
			require.Zero(t, count)
			require.NoError(t, db.Model(&app.Token{}).Where(app.Token{ID: globalToken.ID}).Count(&count).Error)
			if tc.service {
				require.Zero(t, count)
			} else {
				require.EqualValues(t, 1, count)
				grants, err := authz.New(authz.Params{DB: s.deps.DB}).LoadBindingGrants(ctx, foreign.ID, member.ID)
				require.NoError(t, err)
				require.Len(t, grants, 1)
			}
			require.NoError(t, db.Unscoped().Where(app.AccountRole{AccountID: member.ID}).Find(&legacyAfter).Error)
			require.Equal(t, legacyBefore, legacyAfter)
			require.NoError(t, s.deps.Client.AddOrgRole(ctx, org.ID, member.ID, app.RoleTypeOrgReadOnly))
			var regranted []app.RoleBinding
			require.NoError(t, db.Where(app.RoleBinding{OrgID: org.ID, PrincipalID: member.ID}).Find(&regranted).Error)
			require.Len(t, regranted, 1)
			require.Equal(t, ids[roles.OrgReader], regranted[0].RoleID)
			require.NotContains(t, []string{bindings[0].ID, bindings[1].ID, narrow.ID}, regranted[0].ID)
			require.Error(t, s.deps.Client.RemoveOrgAccess(ctx, org.ID, admin.ID, false))
			require.Error(t, s.deps.Client.SetOrgRole(ctx, org.ID, admin.ID, app.RoleTypeOrgReadOnly))
		})
	}
}

func (s *DeleteServiceAccountTestSuite) TestNativeInviteReplayDoesNotRestoreAuthority() {
	t := s.T()
	ctx, admin := s.deps.Seeder.EnsureAccount(context.Background(), t)
	ctx, org := s.deps.Seeder.EnsureOrg(ctx, t)
	ids := s.standardRoleIDs(ctx, org.ID)
	db := s.deps.DB.WithContext(ctx)
	require.NoError(t, s.deps.Client.AddOrgRole(ctx, org.ID, admin.ID, app.RoleTypeOrgAdmin))
	member := s.deps.Seeder.CreateAccount(ctx, t)
	orgScope := permissions.BindingScope{Kind: permissions.KindOrg, ID: org.ID}
	adminAccess := []app.OrgInviteBinding{{RoleID: ids[roles.OrgAdmin], Scope: orgScope}}
	older := app.OrgInvite{OrgID: org.ID, Email: member.Email, Status: app.OrgInviteStatusPending, Bindings: adminAccess, CreatedAt: time.Now().Add(-time.Hour)}
	require.NoError(t, db.Create(&older).Error)
	require.NoError(t, db.Model(&older).UpdateColumn("email", strings.ToUpper(member.Email)).Error)
	invite := app.OrgInvite{OrgID: org.ID, Org: *org, Email: member.Email, Status: app.OrgInviteStatusPending, Bindings: adminAccess}
	require.NoError(t, db.Create(&invite).Error)
	require.NoError(t, db.Model(&invite).Updates(app.OrgInvite{Bindings: []app.OrgInviteBinding{{RoleID: ids[roles.OrgReader], Scope: orgScope}}}).Error)
	invite.Bindings = adminAccess
	require.Error(t, s.deps.Client.AcceptInvite(ctx, &older, member))
	require.NoError(t, s.deps.Client.AcceptInvite(ctx, &invite, member))
	require.ErrorIs(t, db.Take(&app.OrgInvite{ID: older.ID}).Error, gorm.ErrRecordNotFound)
	var binding app.RoleBinding
	require.NoError(t, db.Where(app.RoleBinding{OrgID: org.ID, PrincipalID: member.ID}).Take(&binding).Error)
	require.Equal(t, ids[roles.OrgReader], binding.RoleID)
	narrow, err := s.deps.Client.GrantBinding(ctx, org.ID, member.ID, account.BindingAssignment{
		RoleID: ids[roles.AppReader], Scope: permissions.BindingScope{Kind: permissions.KindOrg, ID: org.ID},
	})
	require.NoError(t, err)
	require.NoError(t, s.deps.Client.RevokeBinding(ctx, org.ID, member.ID, binding.ID))
	require.NoError(t, s.deps.Client.AcceptInvite(ctx, &invite, member))
	var count int64
	require.NoError(t, db.Model(&app.RoleBinding{}).Where(app.RoleBinding{OrgID: org.ID, PrincipalID: member.ID}).Count(&count).Error)
	require.EqualValues(t, 1, count)
	require.NoError(t, db.Where(app.RoleBinding{ID: narrow.ID}).Take(&app.RoleBinding{}).Error)
	require.NoError(t, db.Model(&app.RoleBinding{}).Where(app.RoleBinding{ID: binding.ID}).Count(&count).Error)
	require.Zero(t, count)
	require.NoError(t, s.deps.Client.RemoveOrgAccess(ctx, org.ID, member.ID, false))
	require.Error(t, s.deps.Client.AcceptInvite(ctx, &invite, member))
	require.NoError(t, db.Model(&app.RoleBinding{}).Where(app.RoleBinding{OrgID: org.ID, PrincipalID: member.ID}).Count(&count).Error)
	require.Zero(t, count)
}

func (s *DeleteServiceAccountTestSuite) TestScopedInviteAccept() {
	t := s.T()
	ctx, admin := s.deps.Seeder.EnsureAccount(context.Background(), t)
	ctx, org := s.deps.Seeder.EnsureOrg(ctx, t)
	ids := s.standardRoleIDs(ctx, org.ID)
	db := s.deps.DB.WithContext(ctx)
	require.NoError(t, s.deps.Client.AddOrgRole(ctx, org.ID, admin.ID, app.RoleTypeOrgAdmin))
	acme, existing, removed := s.deps.Seeder.CreateApp(ctx, t), s.deps.Seeder.CreateApp(ctx, t), s.deps.Seeder.CreateApp(ctx, t)
	appScope := func(id string) permissions.BindingScope {
		return permissions.BindingScope{Kind: permissions.KindApp, ID: id}
	}
	invite := func(member *app.Account, bindings []app.OrgInviteBinding) app.OrgInvite {
		invite := app.OrgInvite{OrgID: org.ID, Org: *org, Email: member.Email, Status: app.OrgInviteStatusPending, Bindings: bindings}
		require.NoError(t, db.Create(&invite).Error)
		return invite
	}
	memberBindings := func(member *app.Account) []app.RoleBinding {
		var bindings []app.RoleBinding
		require.NoError(t, db.Where(app.RoleBinding{OrgID: org.ID, PrincipalID: member.ID}).Order("role_id").Find(&bindings).Error)
		return bindings
	}
	inviteStatus := func(invite app.OrgInvite) app.OrgInviteStatus {
		require.NoError(t, db.Where(app.OrgInvite{ID: invite.ID}).Take(&invite).Error)
		return invite.Status
	}

	member := s.deps.Seeder.CreateAccount(ctx, t)
	prior := app.RoleBinding{OrgID: org.ID, PrincipalType: app.BindingPrincipalAccount, PrincipalID: member.ID,
		RoleID: ids[roles.AppReader], ScopeKind: permissions.KindApp, ScopeID: existing.ID, Source: app.BindingSourceCustomer}
	require.NoError(t, db.Create(&prior).Error)
	accepted := invite(member, []app.OrgInviteBinding{{RoleID: ids[roles.AppEditor], Scope: appScope(acme.ID)}, {RoleID: ids[roles.AppReader], Scope: appScope(existing.ID)}})
	require.NoError(t, s.deps.Client.AcceptInvite(ctx, &accepted, member))
	got := map[string]string{}
	for _, binding := range memberBindings(member) {
		got[binding.ScopeID] = binding.RoleID
	}
	require.Equal(t, map[string]string{acme.ID: ids[roles.AppEditor], existing.ID: ids[roles.AppReader]}, got)
	require.Equal(t, app.OrgInviteStatusAccepted, inviteStatus(accepted))

	stale := s.deps.Seeder.CreateAccount(ctx, t)
	pending := invite(stale, []app.OrgInviteBinding{{RoleID: ids[roles.AppEditor], Scope: appScope(acme.ID)}, {RoleID: ids[roles.AppEditor], Scope: appScope(removed.ID)}})
	require.NoError(t, db.Delete(removed).Error)
	var accessError account.AccessError
	require.ErrorAs(t, s.deps.Client.AcceptInvite(ctx, &pending, stale), &accessError)
	require.Equal(t, "scope_not_found", accessError.Code)
	require.Equal(t, 1, *accessError.BindingIndex)
	require.Empty(t, memberBindings(stale))
	require.Equal(t, app.OrgInviteStatusPending, inviteStatus(pending))

	empty := s.deps.Seeder.CreateAccount(ctx, t)
	none := invite(empty, []app.OrgInviteBinding{})
	require.Error(t, s.deps.Client.AcceptInvite(ctx, &none, empty))
	require.Empty(t, memberBindings(empty))
	require.Equal(t, app.OrgInviteStatusPending, inviteStatus(none))
}

func (s *DeleteServiceAccountTestSuite) TestNativeFederationRoleReplacement() {
	t := s.T()
	ctx, admin := s.deps.Seeder.EnsureAccount(context.Background(), t)
	ctx, org := s.deps.Seeder.EnsureOrg(ctx, t)
	ids := s.standardRoleIDs(ctx, org.ID)
	db := s.deps.DB.WithContext(ctx)
	require.NoError(t, s.deps.Client.AddOrgRole(ctx, org.ID, admin.ID, app.RoleTypeOrgAdmin))
	policy := app.OIDCTrustPolicy{OrgID: org.ID, CreatedByID: admin.ID, Name: "acme", Enabled: true,
		IssuerURL: "https://example.com", Audience: "nuon", Role: string(app.RoleTypeOrgAdmin)}
	require.NoError(t, s.deps.Client.CreateTrustPolicy(ctx, &policy))
	require.NoError(t, db.Where(app.OIDCTrustPolicy{ID: policy.ID}).Take(&policy).Error)
	var legacy int64
	require.NoError(t, db.Model(&app.AccountRole{}).Where(app.AccountRole{AccountID: policy.ServiceAccountID}).Count(&legacy).Error)
	require.Zero(t, legacy)
	a := s.deps.Seeder.CreateApp(ctx, t)
	narrow, err := s.deps.Client.GrantBinding(ctx, org.ID, policy.ServiceAccountID, account.BindingAssignment{
		RoleID: ids[roles.AppReader], Scope: permissions.BindingScope{Kind: permissions.KindApp, ID: a.ID},
	})
	require.NoError(t, err)
	before := policy
	token, err := s.deps.Client.IssueFederatedToken(ctx, &before)
	require.NoError(t, err)
	policy.Role = string(app.RoleTypeOrgReadOnly)
	require.NoError(t, s.deps.Client.UpdateTrustPolicy(ctx, &policy))
	require.NoError(t, db.Where(app.RoleBinding{ID: narrow.ID}).Take(&app.RoleBinding{}).Error)
	var binding app.RoleBinding
	require.NoError(t, db.Where(app.RoleBinding{PrincipalID: policy.ServiceAccountID, ScopeKind: permissions.KindOrg}).Take(&binding).Error)
	require.Equal(t, ids[roles.OrgReader], binding.RoleID)
	_, err = s.deps.Client.IssueFederatedToken(ctx, &before)
	require.Error(t, err)
	require.NoError(t, db.Where(app.Token{ID: token.ID}).Take(&app.Token{}).Error)
	require.NoError(t, db.Where(app.OIDCTrustPolicy{ID: policy.ID}).Take(&policy).Error)
	policy.Enabled = false
	require.NoError(t, s.deps.Client.UpdateTrustPolicy(ctx, &policy))
	var count int64
	require.NoError(t, db.Model(&app.Token{}).Where(app.Token{ID: token.ID}).Count(&count).Error)
	require.Zero(t, count)
	require.NoError(t, s.deps.Client.DeleteTrustPolicy(ctx, org.ID, policy.ID))
	require.NoError(t, db.Model(&app.RoleBinding{}).Where(app.RoleBinding{PrincipalID: policy.ServiceAccountID}).Count(&count).Error)
	require.Zero(t, count)
	require.NoError(t, db.Unscoped().Model(&app.RoleBinding{}).Where(app.RoleBinding{PrincipalID: policy.ServiceAccountID}).Count(&count).Error)
	require.EqualValues(t, 3, count)
	require.ErrorIs(t, db.Where(app.Account{ID: policy.ServiceAccountID}).Take(&app.Account{}).Error, gorm.ErrRecordNotFound)
	subject := domains.NewAccountID()
	created, err := s.deps.Client.CreateOrgServiceAccount(ctx, org.ID, subject, "invalid", app.RoleTypeRunner)
	require.Error(t, err)
	require.Nil(t, created)
	require.NoError(t, db.Unscoped().Model(&app.Account{}).Where(app.Account{Subject: subject}).Count(&count).Error)
	require.Zero(t, count)
}

func (s *DeleteServiceAccountTestSuite) TestConcurrentNativeOrgRoleChangesKeepAnAdmin() {
	t := s.T()
	ctx, first := s.deps.Seeder.EnsureAccount(context.Background(), t)
	ctx, org := s.deps.Seeder.EnsureOrg(ctx, t)
	ids := s.standardRoleIDs(ctx, org.ID)
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	second := s.deps.Seeder.CreateAccount(ctx, t)
	for _, id := range []string{first.ID, second.ID} {
		require.NoError(t, s.deps.Client.AddOrgRole(ctx, org.ID, id, app.RoleTypeOrgAdmin))
	}
	start := make(chan struct{})
	results := make(chan error, 2)
	for _, id := range []string{first.ID, second.ID} {
		go func() {
			<-start
			results <- s.deps.Client.SetOrgRole(ctx, org.ID, id, app.RoleTypeOrgReadOnly)
		}()
	}
	close(start)
	successes := 0
	for range 2 {
		if err := <-results; err == nil {
			successes++
		} else {
			require.ErrorContains(t, err, "last org admin")
		}
	}
	require.Equal(t, 1, successes)
	var count int64
	require.NoError(t, s.deps.DB.Model(&app.RoleBinding{}).Where(app.RoleBinding{OrgID: org.ID, RoleID: ids[roles.OrgAdmin]}).Count(&count).Error)
	require.EqualValues(t, 1, count)
}

func (s *DeleteServiceAccountTestSuite) TestAtomicAccountAccess() {
	t := s.T()
	ctx, admin := s.deps.Seeder.EnsureAccount(context.Background(), t)
	ctx, org := s.deps.Seeder.EnsureOrg(ctx, t)
	ids := s.standardRoleIDs(ctx, org.ID)
	client, db := s.deps.Client, s.deps.DB.WithContext(ctx)
	require.NoError(t, client.AddOrgRole(ctx, org.ID, admin.ID, app.RoleTypeOrgAdmin))
	target := s.deps.Seeder.CreateAccount(ctx, t)
	require.NoError(t, client.AddOrgRole(ctx, org.ID, target.ID, app.RoleTypeOrgReadOnly))
	a, b := s.deps.Seeder.CreateApp(ctx, t), s.deps.Seeder.CreateApp(ctx, t)
	read := func() *account.AccountAccess {
		result, err := client.GetAccountAccess(ctx, org.ID, target.ID)
		require.NoError(t, err)
		return result
	}
	initial := read()
	require.True(t, initial.Manage.Allowed)
	require.Len(t, initial.Bindings, 1)
	request := account.SetAccountAccessRequest{CatalogRevision: initial.CatalogRevision, Bindings: []account.AccessAssignment{
		{BindingID: initial.Bindings[0].ID},
		{RoleID: ids[roles.AppEditor], Scope: permissions.BindingScope{Kind: permissions.KindApp, ID: a.ID}},
	}}
	for name, tc := range map[string]struct {
		etag string
		code string
	}{
		"missing precondition": {"", "access_precondition_required"},
		"wildcard":             {"*", "concrete_access_precondition_required"},
		"weak precondition":    {"W/" + initial.ETag(), "access_changed"},
		"stale precondition":   {`"stale"`, "access_changed"},
	} {
		s.Run(name, func() {
			_, err := client.SetAccountAccess(ctx, org.ID, target.ID, tc.etag, request)
			var failure account.AccessError
			require.ErrorAs(s.T(), err, &failure)
			require.Equal(s.T(), tc.code, failure.Code)
			require.Equal(s.T(), initial.ETag(), read().ETag())
		})
	}
	saved, err := client.SetAccountAccess(ctx, org.ID, target.ID, initial.ETag(), request)
	require.NoError(t, err)
	require.Len(t, saved.Bindings, 2)
	require.NotEqual(t, initial.ETag(), saved.ETag())
	require.Equal(t, saved.ETag(), read().ETag())
	var audit []app.AccessAuditEvent
	require.NoError(t, db.Where(app.AccessAuditEvent{OrgID: org.ID, AccountID: target.ID}).Order("created_at, id").Find(&audit).Error)
	require.Len(t, audit, 2)
	require.Equal(t, "org_role_add", audit[0].Source)
	require.Equal(t, "account_access_replace", audit[1].Source)
	require.Equal(t, admin.ID, audit[1].ActorAccountID)
	require.Len(t, audit[1].BeforeBindings, 1)
	require.Len(t, audit[1].AfterBindings, 2)
	noOp := account.SetAccountAccessRequest{CatalogRevision: saved.CatalogRevision, Bindings: []account.AccessAssignment{
		{RoleID: ids[roles.AppEditor], Scope: permissions.BindingScope{Kind: permissions.KindApp, ID: a.ID}},
		{BindingID: initial.Bindings[0].ID},
		{BindingID: initial.Bindings[0].ID},
	}}
	unchanged, err := client.SetAccountAccess(ctx, org.ID, target.ID, saved.ETag(), noOp)
	require.NoError(t, err)
	require.Equal(t, saved, unchanged)
	var count int64
	require.NoError(t, db.Model(&app.AccessAuditEvent{}).Where(app.AccessAuditEvent{OrgID: org.ID, AccountID: target.ID}).Count(&count).Error)
	require.EqualValues(t, 2, count)
	invalid := noOp
	invalid.Bindings = append(slices.Clone(noOp.Bindings), account.AccessAssignment{RoleID: ids[roles.AppReader], Scope: permissions.BindingScope{Kind: permissions.KindApp, ID: b.ID}}, account.AccessAssignment{RoleID: ids[roles.AppReader], Scope: permissions.BindingScope{Kind: permissions.KindApp, ID: domains.NewAppID()}})
	_, err = client.SetAccountAccess(ctx, org.ID, target.ID, saved.ETag(), invalid)
	var failure account.AccessError
	require.ErrorAs(t, err, &failure)
	require.Equal(t, "scope_not_found", failure.Code)
	require.Equal(t, 4, *failure.BindingIndex)
	require.Equal(t, saved.ETag(), read().ETag())
	invalid.Bindings = append(slices.Clone(noOp.Bindings), account.AccessAssignment{RoleID: domains.NewRoleID(), Scope: permissions.BindingScope{Kind: permissions.KindApp, ID: b.ID}})
	_, err = client.SetAccountAccess(ctx, org.ID, target.ID, saved.ETag(), invalid)
	require.ErrorAs(t, err, &failure)
	require.Equal(t, "role_not_found", failure.Code)
	require.Equal(t, 3, *failure.BindingIndex)
	legacy, err := client.GrantBinding(ctx, org.ID, target.ID, account.BindingAssignment{RoleID: ids[roles.AppReader], Scope: permissions.BindingScope{Kind: permissions.KindApp, ID: b.ID}})
	require.NoError(t, err)
	_, err = client.SetAccountAccess(ctx, org.ID, target.ID, saved.ETag(), noOp)
	var conflict account.AccessError
	require.ErrorAs(t, err, &conflict)
	require.Equal(t, "access_changed", conflict.Code)
	current := read()
	start := make(chan struct{})
	results := make(chan error, 2)
	for _, id := range []string{a.ID, b.ID} {
		go func() {
			<-start
			_, err := client.SetAccountAccess(ctx, org.ID, target.ID, current.ETag(), account.SetAccountAccessRequest{CatalogRevision: current.CatalogRevision, Bindings: []account.AccessAssignment{{RoleID: ids[roles.AppEditor], Scope: permissions.BindingScope{Kind: permissions.KindApp, ID: id}}}})
			results <- err
		}()
	}
	close(start)
	successes := 0
	for range 2 {
		if err := <-results; err == nil {
			successes++
		} else {
			require.ErrorAs(t, err, &conflict)
			require.Equal(t, "access_changed", conflict.Code)
		}
	}
	require.Equal(t, 1, successes)
	_, err = client.SetAccountAccess(ctx, org.ID, target.ID, read().ETag(), account.SetAccountAccessRequest{CatalogRevision: current.CatalogRevision, Bindings: []account.AccessAssignment{{BindingID: legacy.ID}}})
	require.ErrorAs(t, err, &failure)
	require.Equal(t, "binding_not_found", failure.Code)
	require.Equal(t, 0, *failure.BindingIndex)

	s.deps.Seeder.CreateAppConfig(ctx, t, a.ID)
	install := s.deps.Seeder.CreateInstall(ctx, t, a)
	_, err = client.GrantBinding(ctx, org.ID, target.ID, account.BindingAssignment{RoleID: ids[roles.InstallReader], Scope: permissions.BindingScope{Kind: permissions.KindInstall, ID: install.ID}})
	require.NoError(t, err)
	scoped := read()
	retain := account.SetAccountAccessRequest{CatalogRevision: scoped.CatalogRevision, Bindings: []account.AccessAssignment{}}
	for _, binding := range scoped.Bindings {
		if binding.ScopeKind == permissions.KindInstall {
			require.Equal(t, "valid", binding.Status)
			require.Equal(t, install.Name, binding.ScopeLabel)
		}
		retain.Bindings = append(retain.Bindings, account.AccessAssignment{BindingID: binding.ID})
	}
	saved, err = client.SetAccountAccess(ctx, org.ID, target.ID, scoped.ETag(), retain)
	require.NoError(t, err)
	require.Equal(t, scoped, saved)

	retain.Bindings = append(retain.Bindings, account.AccessAssignment{RoleID: ids[roles.AppAdmin], Scope: permissions.BindingScope{Kind: permissions.KindOrg, ID: org.ID}})
	orgWide, err := client.SetAccountAccess(ctx, org.ID, target.ID, saved.ETag(), retain)
	require.NoError(t, err)
	require.True(t, slices.ContainsFunc(orgWide.Bindings, func(binding account.AccessBinding) bool {
		return binding.RoleID == ids[roles.AppAdmin] && binding.ScopeKind == permissions.KindOrg && binding.Status == "valid"
	}))
}

func (s *DeleteServiceAccountTestSuite) TestAtomicAccessHistoricalAndCatalogChanges() {
	t := s.T()
	ctx, admin := s.deps.Seeder.EnsureAccount(context.Background(), t)
	ctx, org := s.deps.Seeder.EnsureOrg(ctx, t)
	ids := s.standardRoleIDs(ctx, org.ID)
	client, db := s.deps.Client, s.deps.DB.WithContext(ctx)
	require.NoError(t, client.AddOrgRole(ctx, org.ID, admin.ID, app.RoleTypeOrgAdmin))
	target := s.deps.Seeder.CreateAccount(ctx, t)
	require.NoError(t, client.AddOrgRole(ctx, org.ID, target.ID, app.RoleTypeOrgReadOnly))
	resource := s.deps.Seeder.CreateApp(ctx, t)
	custom := app.RoleDefinition{OrgID: org.ID, Title: "Acme historical reader", Description: "Existing custom access", Permissions: []permissions.PermissionRef{permissions.AppReadOp.Ref()}, Scopes: []permissions.ResourceKind{permissions.KindApp}}
	require.NoError(t, db.Create(&custom).Error)
	historical := app.RoleBinding{OrgID: org.ID, PrincipalType: app.BindingPrincipalAccount, PrincipalID: target.ID, RoleID: custom.ID, ScopeKind: permissions.KindApp, ScopeID: resource.ID, Source: app.BindingSourceBackfill}
	require.NoError(t, db.Create(&historical).Error)
	require.NoError(t, db.Delete(resource).Error)
	before, err := client.GetAccountAccess(ctx, org.ID, target.ID)
	require.NoError(t, err)
	request := account.SetAccountAccessRequest{CatalogRevision: before.CatalogRevision, Bindings: []account.AccessAssignment{}}
	for _, binding := range before.Bindings {
		request.Bindings = append(request.Bindings, account.AccessAssignment{BindingID: binding.ID})
	}
	unchanged, err := client.SetAccountAccess(ctx, org.ID, target.ID, before.ETag(), request)
	require.NoError(t, err)
	require.Equal(t, before.ETag(), unchanged.ETag())
	request.Bindings = []account.AccessAssignment{{BindingID: historical.ID}}
	_, err = client.SetAccountAccess(ctx, org.ID, target.ID, before.ETag(), request)
	var failure account.AccessError
	require.ErrorAs(t, err, &failure)
	require.Equal(t, "effective_access_required", failure.Code)
	request.Bindings = []account.AccessAssignment{{RoleID: custom.ID, Scope: permissions.BindingScope{Kind: permissions.KindApp, ID: "*"}}}
	_, err = client.SetAccountAccess(ctx, org.ID, target.ID, before.ETag(), request)
	require.ErrorAs(t, err, &failure)
	require.Equal(t, "role_not_assignable", failure.Code)
	require.NoError(t, db.Model(&app.RoleDefinition{}).Where(app.RoleDefinition{ID: ids[roles.AppEditor]}).UpdateColumn("description", "Updated reviewed role").Error)
	request.Bindings = []account.AccessAssignment{{RoleID: ids[roles.AppEditor], Scope: permissions.BindingScope{Kind: permissions.KindApp, ID: "*"}}}
	_, err = client.SetAccountAccess(ctx, org.ID, target.ID, before.ETag(), request)
	require.ErrorAs(t, err, &failure)
	require.Equal(t, "role_catalog_changed", failure.Code)
	self, err := client.GetAccountAccess(ctx, org.ID, admin.ID)
	require.NoError(t, err)
	require.Equal(t, "self_edit_forbidden", self.Manage.Reason)
	_, err = client.SetAccountAccess(ctx, org.ID, admin.ID, self.ETag(), account.SetAccountAccessRequest{CatalogRevision: self.CatalogRevision, Bindings: []account.AccessAssignment{}})
	require.ErrorAs(t, err, &failure)
	require.Equal(t, "self_edit_forbidden", failure.Code)
	protected := app.RoleBinding{OrgID: org.ID, PrincipalType: app.BindingPrincipalAccount, PrincipalID: target.ID, RoleID: ids[roles.AppReader], ScopeKind: permissions.KindApp, ScopeID: "*", Source: app.BindingSourceSystem}
	require.NoError(t, db.Create(&protected).Error)
	managed, err := client.GetAccountAccess(ctx, org.ID, target.ID)
	require.NoError(t, err)
	require.Equal(t, "resource_managed_account", managed.Manage.Reason)
	require.Len(t, managed.ProtectedBindings, 1)
	_, err = client.SetAccountAccess(ctx, org.ID, target.ID, managed.ETag(), account.SetAccountAccessRequest{CatalogRevision: managed.CatalogRevision, Bindings: []account.AccessAssignment{}})
	require.ErrorAs(t, err, &failure)
	require.Equal(t, "resource_managed_account", failure.Code)
}

func (s *DeleteServiceAccountTestSuite) TestAtomicAccessAuditFailureRollsBack() {
	t := s.T()
	ctx, admin := s.deps.Seeder.EnsureAccount(context.Background(), t)
	ctx, org := s.deps.Seeder.EnsureOrg(ctx, t)
	ids := s.standardRoleIDs(ctx, org.ID)
	client, db := s.deps.Client, s.deps.DB.WithContext(ctx)
	require.NoError(t, client.AddOrgRole(ctx, org.ID, admin.ID, app.RoleTypeOrgAdmin))
	target := s.deps.Seeder.CreateAccount(ctx, t)
	require.NoError(t, client.AddOrgRole(ctx, org.ID, target.ID, app.RoleTypeOrgReadOnly))
	before, err := client.GetAccountAccess(ctx, org.ID, target.ID)
	require.NoError(t, err)
	const callback = "test:reject_access_audit"
	require.NoError(t, db.Callback().Create().Before("gorm:create").Register(callback, func(tx *gorm.DB) {
		if tx.Statement.Table == "access_audit_events" {
			tx.AddError(fmt.Errorf("audit storage unavailable"))
		}
	}))
	t.Cleanup(func() { db.Callback().Create().Remove(callback) })
	_, err = client.SetAccountAccess(ctx, org.ID, target.ID, before.ETag(), account.SetAccountAccessRequest{CatalogRevision: before.CatalogRevision, Bindings: []account.AccessAssignment{{RoleID: ids[roles.AppEditor], Scope: permissions.BindingScope{Kind: permissions.KindApp, ID: "*"}}}})
	require.ErrorContains(t, err, "audit storage unavailable")
	after, err := client.GetAccountAccess(ctx, org.ID, target.ID)
	require.NoError(t, err)
	require.Equal(t, before, after)
	var count int64
	require.NoError(t, db.Model(&app.AccessAuditEvent{}).Where(app.AccessAuditEvent{OrgID: org.ID, AccountID: target.ID}).Count(&count).Error)
	require.EqualValues(t, 1, count)
}

func (s *DeleteServiceAccountTestSuite) TestAtomicAccessFinalAdminAndStaleCleanup() {
	t := s.T()
	ctx, caller := s.deps.Seeder.EnsureAccount(context.Background(), t)
	ctx, org := s.deps.Seeder.EnsureOrg(ctx, t)
	ids := s.standardRoleIDs(ctx, org.ID)
	client, db := s.deps.Client, s.deps.DB.WithContext(ctx)
	manager := app.RoleDefinition{OrgID: org.ID, Title: "Acme legacy manager", Description: "Equivalent authority without a standard admin membership", Permissions: []permissions.PermissionRef{permissions.OrgRead.Ref(), permissions.OrgWrite.Ref(), permissions.OrgAccessRead.Ref()}, Scopes: []permissions.ResourceKind{permissions.KindOrg}}
	require.NoError(t, db.Create(&manager).Error)
	require.NoError(t, db.Create(&app.RoleBinding{OrgID: org.ID, PrincipalType: app.BindingPrincipalAccount, PrincipalID: caller.ID, RoleID: manager.ID, ScopeKind: permissions.KindOrg, ScopeID: org.ID, Source: app.BindingSourceBackfill}).Error)
	target := s.deps.Seeder.CreateAccount(ctx, t)
	require.NoError(t, client.AddOrgRole(ctx, org.ID, target.ID, app.RoleTypeOrgAdmin))
	before, err := client.GetAccountAccess(ctx, org.ID, target.ID)
	require.NoError(t, err)
	_, err = client.SetAccountAccess(ctx, org.ID, target.ID, before.ETag(), account.SetAccountAccessRequest{CatalogRevision: before.CatalogRevision, Bindings: []account.AccessAssignment{{RoleID: ids[roles.OrgReader], Scope: permissions.BindingScope{Kind: permissions.KindOrg, ID: org.ID}}}})
	var failure account.AccessError
	require.ErrorAs(t, err, &failure)
	require.Equal(t, "final_org_admin_required", failure.Code)
	after, err := client.GetAccountAccess(ctx, org.ID, target.ID)
	require.NoError(t, err)
	require.Equal(t, before, after)
	stale := s.deps.Seeder.CreateAccount(ctx, t)
	resource := s.deps.Seeder.CreateApp(ctx, t)
	require.NoError(t, db.Create(&app.RoleBinding{OrgID: org.ID, PrincipalType: app.BindingPrincipalAccount, PrincipalID: stale.ID, RoleID: ids[roles.AppReader], ScopeKind: permissions.KindApp, ScopeID: resource.ID, Source: app.BindingSourceCustomer}).Error)
	require.NoError(t, db.Delete(resource).Error)
	before, err = client.GetAccountAccess(ctx, org.ID, stale.ID)
	require.NoError(t, err)
	require.Equal(t, "missing_scope", before.Bindings[0].Status)
	after, err = client.SetAccountAccess(ctx, org.ID, stale.ID, before.ETag(), account.SetAccountAccessRequest{CatalogRevision: before.CatalogRevision, Bindings: []account.AccessAssignment{}})
	require.NoError(t, err)
	require.Empty(t, after.Bindings)
	_, err = client.GetAccountAccess(ctx, org.ID, stale.ID)
	require.ErrorIs(t, err, gorm.ErrRecordNotFound)
}

func (s *DeleteServiceAccountTestSuite) TestNativeWorkloadLifecycle() {
	t := s.T()
	ctx, _ := s.deps.Seeder.EnsureAccount(context.Background(), t)
	ctx, org := s.deps.Seeder.EnsureOrg(ctx, t)
	ids := s.standardRoleIDs(ctx, org.ID)
	db := s.deps.DB.WithContext(ctx)
	a := s.deps.Seeder.CreateApp(ctx, t)
	s.deps.Seeder.CreateAppConfig(ctx, t, a.ID)
	install := s.deps.Seeder.CreateInstall(ctx, t, a)
	job := s.deps.Seeder.CreateRunnerJob(ctx, t, install.ID, "installs")
	var runner app.Runner
	require.NoError(t, db.Where(app.Runner{ID: job.RunnerID}).Take(&runner).Error)
	require.NoError(t, db.Model(&app.RunnerGroup{}).Where(app.RunnerGroup{ID: runner.RunnerGroupID}).Updates(map[string]any{
		"type": app.RunnerGroupTypeInstall, "owner_type": "installs", "owner_id": install.ID,
	}).Error)
	version := s.deps.Seeder.CreateInstallStackVersion(ctx, t, install.ID, install.InstallStack.ID, install.AppConfigID)
	foreignCtx, _ := s.deps.Seeder.EnsureOrg(ctx, t)
	client := authz.New(authz.Params{DB: s.deps.DB})
	catalog, err := permissions.DefaultCatalog()
	require.NoError(t, err)
	start := make(chan struct{})
	results := make(chan error, 3)
	for range 3 {
		go func() {
			<-start
			_, err := s.deps.Client.EnsureRunner(ctx, runner.ID)
			results <- err
		}()
	}
	close(start)
	for range 3 {
		require.NoError(t, <-results)
	}
	for name, tc := range map[string]struct {
		ensure    func(context.Context) (string, error)
		restore   func(context.Context) error
		roles     map[roles.Key]permissions.BindingScope
		operation permissions.OperationID
		target    permissions.BindingScope
	}{
		"runner": {
			ensure: func(ctx context.Context) (string, error) {
				acct, err := s.deps.Client.EnsureRunner(ctx, runner.ID)
				if err != nil {
					return "", err
				}
				return acct.ID, nil
			},
			restore:   func(ctx context.Context) error { return s.deps.Client.RestoreRunner(ctx, runner.ID) },
			roles:     map[roles.Key]permissions.BindingScope{roles.Runner: {Kind: permissions.KindRunner, ID: runner.ID}, roles.RunnerInstall: {Kind: permissions.KindInstall, ID: install.ID}},
			operation: permissions.RunnerHealthReport, target: permissions.BindingScope{Kind: permissions.KindRunner, ID: runner.ID},
		},
		"job": {
			ensure: func(ctx context.Context) (string, error) {
				owner, err := s.deps.Client.EnsureRunnerJob(ctx, job.ID)
				if err != nil {
					return "", err
				}
				return owner.AccountID, nil
			},
			roles:     map[roles.Key]permissions.BindingScope{roles.RunnerJob: {Kind: permissions.KindRunnerJob, ID: job.ID}, roles.JobRunner: {Kind: permissions.KindRunner, ID: runner.ID}, roles.JobInstall: {Kind: permissions.KindInstall, ID: install.ID}},
			operation: permissions.RunnerJobReport, target: permissions.BindingScope{Kind: permissions.KindRunnerJob, ID: job.ID},
		},
		"stack": {
			ensure: func(ctx context.Context) (string, error) {
				owner, err := s.deps.Client.EnsureStack(ctx, install.InstallStack.ID)
				if err != nil {
					return "", err
				}
				return owner.AccountID, nil
			},
			restore:   func(ctx context.Context) error { return s.deps.Client.RestoreStack(ctx, install.InstallStack.ID) },
			roles:     map[roles.Key]permissions.BindingScope{roles.Stack: {Kind: permissions.KindInstall, ID: install.ID}},
			operation: permissions.StackReport, target: permissions.BindingScope{Kind: permissions.KindInstall, ID: install.ID},
		},
		"collector": {
			ensure: func(ctx context.Context) (string, error) {
				owner, err := s.deps.Client.EnsureTelemetryCollector(ctx, org.ID, install.ID)
				if err != nil {
					return "", err
				}
				return owner.AccountID, nil
			},
			roles:     map[roles.Key]permissions.BindingScope{roles.TelemetryCollector: {Kind: permissions.KindInstall, ID: install.ID}},
			operation: permissions.TelemetryTokenCreate, target: permissions.BindingScope{Kind: permissions.KindInstall, ID: install.ID},
		},
		"phone home": {
			ensure: func(ctx context.Context) (string, error) {
				owner, err := s.deps.Client.EnsurePhoneHomeServiceAccount(ctx, org.ID, install.InstallStack.ID, version.ID)
				if err != nil {
					return "", err
				}
				return owner.AccountID, nil
			},
			roles:     map[roles.Key]permissions.BindingScope{roles.PhoneHome: {Kind: permissions.KindPhoneHome, ID: version.ID}},
			operation: permissions.StackVersionReport, target: permissions.BindingScope{Kind: permissions.KindPhoneHome, ID: version.ID},
		},
		"log stream": {
			ensure: func(ctx context.Context) (string, error) {
				token, err := s.deps.Client.IssueLogStreamToken(ctx, org.ID, *job.LogStreamID, time.Hour)
				if err != nil {
					return "", err
				}
				return token.AccountID, nil
			},
			roles:     map[roles.Key]permissions.BindingScope{roles.LogStream: {Kind: permissions.KindLogStream, ID: *job.LogStreamID}},
			operation: permissions.LogStreamAppend, target: permissions.BindingScope{Kind: permissions.KindLogStream, ID: *job.LogStreamID},
		},
	} {
		s.Run(name, func() {
			t := s.T()
			principalID, err := tc.ensure(ctx)
			require.NoError(t, err)
			again, err := tc.ensure(ctx)
			require.NoError(t, err)
			require.Equal(t, principalID, again)
			_, err = tc.ensure(foreignCtx)
			require.Error(t, err)
			var bindings []app.RoleBinding
			require.NoError(t, db.Where(app.RoleBinding{PrincipalID: principalID}).Find(&bindings).Error)
			require.Len(t, bindings, len(tc.roles))
			actual := map[string]permissions.BindingScope{}
			for _, b := range bindings {
				require.Equal(t, app.BindingSourceSystem, b.Source)
				require.Equal(t, org.ID, b.OrgID)
				actual[b.RoleID] = permissions.BindingScope{Kind: b.ScopeKind, ID: b.ScopeID}
			}
			for key, scope := range tc.roles {
				require.Equal(t, scope, actual[ids[key]])
			}
			var legacy int64
			require.NoError(t, db.Model(&app.AccountRole{}).Where(app.AccountRole{AccountID: principalID}).Count(&legacy).Error)
			require.Zero(t, legacy)
			grants, err := client.LoadBindingGrants(ctx, org.ID, principalID)
			require.NoError(t, err)
			target := permissions.Target{ResolvedTarget: permissions.ResolvedTarget{Scope: permissions.Scope{Kind: tc.target.Kind, ID: tc.target.ID, OrgID: org.ID}, AppID: a.ID, InstallID: install.ID}}
			require.True(t, catalog.Match(permissions.Check{Operation: tc.operation, Target: target, Grants: grants}).Matched)
			target.ID = domains.NewAccountID()
			if target.Kind == permissions.KindInstall {
				target.InstallID = target.ID
			}
			require.False(t, catalog.Match(permissions.Check{Operation: tc.operation, Target: target, Grants: grants}).Matched)
			if tc.restore == nil {
				return
			}
			require.NoError(t, db.Delete(&bindings[0]).Error)
			_, err = tc.ensure(ctx)
			require.ErrorContains(t, err, "revoked")
			require.NoError(t, tc.restore(ctx))
			token, err := s.deps.Client.CreateToken(ctx, principalID, time.Hour)
			require.NoError(t, err)
			var principal app.Account
			require.NoError(t, db.Where(app.Account{ID: principalID}).Take(&principal).Error)
			require.NoError(t, s.deps.Client.DeleteServiceAccount(ctx, principal.Subject))
			var live int64
			require.NoError(t, db.Model(&app.RoleBinding{}).Where(app.RoleBinding{PrincipalID: principalID}).Count(&live).Error)
			require.Zero(t, live)
			_, err = tc.ensure(ctx)
			require.Error(t, err)
			require.NoError(t, tc.restore(ctx))
			again, err = tc.ensure(ctx)
			require.NoError(t, err)
			require.Equal(t, principalID, again)
			require.ErrorIs(t, db.Where(app.Token{ID: token.ID}).Take(&app.Token{}).Error, gorm.ErrRecordNotFound)
			require.NoError(t, db.Model(&app.RoleBinding{}).Where(app.RoleBinding{PrincipalID: principalID}).Count(&live).Error)
			require.EqualValues(t, len(tc.roles), live)
			var original app.RoleBinding
			require.NoError(t, db.Unscoped().Where(app.RoleBinding{ID: bindings[0].ID}).Take(&original).Error)
			require.NotZero(t, original.DeletedAt)
		})
	}
	jobAccount, err := s.deps.Client.EnsureRunnerJob(ctx, job.ID)
	require.NoError(t, err)
	token, err := s.deps.Client.CreateToken(ctx, jobAccount.AccountID, time.Hour)
	require.NoError(t, err)
	require.NoError(t, s.deps.Client.DeleteRunnerJobCredentials(ctx, job.ID))
	var live int64
	require.NoError(t, db.Model(&app.RoleBinding{}).Where(app.RoleBinding{PrincipalID: jobAccount.AccountID}).Count(&live).Error)
	require.Zero(t, live)
	require.ErrorIs(t, db.Where(app.Token{ID: token.ID}).Take(&app.Token{}).Error, gorm.ErrRecordNotFound)
}

func (s *DeleteServiceAccountTestSuite) TestStaticTokenRevocationDuringAccessEdit() {
	t := s.T()
	ctx, admin := s.deps.Seeder.EnsureAccount(context.Background(), t)
	ctx, org := s.deps.Seeder.EnsureOrg(ctx, t)
	s.standardRoleIDs(ctx, org.ID)
	require.NoError(t, s.deps.Client.AddOrgRole(ctx, org.ID, admin.ID, app.RoleTypeOrgAdmin))
	member := s.deps.Seeder.CreateAccount(ctx, t)
	require.NoError(t, s.deps.Client.AddOrgRole(ctx, org.ID, member.ID, app.RoleTypeOrgAdmin))
	token, err := s.deps.Client.IssueToken(ctx, admin.ID, time.Hour, account.IssueTokenRequest{OrgID: org.ID, TokenType: app.TokenTypeStatic})
	require.NoError(t, err)

	edit := s.deps.DB.WithContext(ctx).Begin()
	require.NoError(t, edit.Error)
	defer edit.Rollback()
	require.NoError(t, account.New(account.Params{DB: edit}).SetOrgRole(ctx, org.ID, member.ID, app.RoleTypeOrgReadOnly))

	revokeCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	require.NoError(t, s.deps.Client.DeleteStaticToken(revokeCtx, org.ID, token.ID))
	require.ErrorIs(t, s.deps.DB.Where(app.Token{ID: token.ID}).Take(&app.Token{}).Error, gorm.ErrRecordNotFound)
	require.NoError(t, edit.Commit().Error)
}

func (s *DeleteServiceAccountTestSuite) TestNativeDeletionSerializesIssuance() {
	t := s.T()
	ctx, admin := s.deps.Seeder.EnsureAccount(context.Background(), t)
	ctx, org := s.deps.Seeder.EnsureOrg(ctx, t)
	ids := s.standardRoleIDs(ctx, org.ID)
	require.NoError(t, s.deps.Client.AddOrgRole(ctx, org.ID, admin.ID, app.RoleTypeOrgAdmin))
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	for range 3 {
		principal, err := s.deps.Client.CreateScopedServiceAccount(ctx, org.ID, domains.NewAccountID(), "acme", []account.BindingAssignment{
			{RoleID: ids[roles.OrgReader], Scope: permissions.BindingScope{Kind: permissions.KindOrg, ID: org.ID}},
		})
		require.NoError(t, err)
		start := make(chan struct{})
		issued, deleted := make(chan error, 1), make(chan error, 1)
		go func() {
			<-start
			_, err := s.deps.Client.CreateToken(ctx, principal.ID, time.Hour)
			issued <- err
		}()
		go func() {
			<-start
			deleted <- s.deps.Client.DeleteServiceAccount(ctx, principal.Subject)
		}()
		close(start)
		require.NoError(t, <-deleted)
		if err := <-issued; err != nil {
			require.ErrorIs(t, err, gorm.ErrRecordNotFound)
		}
		var count int64
		db := s.deps.DB.WithContext(ctx)
		require.NoError(t, db.Model(&app.Token{}).Where(app.Token{AccountID: principal.ID}).Count(&count).Error)
		require.Zero(t, count)
		require.NoError(t, db.Model(&app.RoleBinding{}).Where(app.RoleBinding{PrincipalID: principal.ID}).Count(&count).Error)
		require.Zero(t, count)
		require.NoError(t, db.Unscoped().Model(&app.RoleBinding{}).Where(app.RoleBinding{PrincipalID: principal.ID}).Count(&count).Error)
		require.EqualValues(t, 1, count)
	}
}

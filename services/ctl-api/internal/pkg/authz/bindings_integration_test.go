package authz_test

import (
	"context"
	"time"

	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/pkg/generics"
	"github.com/nuonco/nuon/pkg/shortid/domains"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/roles"
	dbmigrations "github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/plugins/migrations"
)

func (s *EnsureStackInstallRoleTestSuite) standardRoleIDs(ctx context.Context, orgID string) map[roles.Key]string {
	require.NoError(s.T(), s.deps.Client.EnsureStandardRoles(ctx, orgID))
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

func (s *EnsureStackInstallRoleTestSuite) TestNativeBindingLifecycle() {
	t := s.T()
	ctx, principal := s.deps.Seeder.EnsureAccount(context.Background(), t)
	ctx, org := s.deps.Seeder.EnsureOrg(ctx, t)
	ids := s.standardRoleIDs(ctx, org.ID)
	db := s.deps.DB.WithContext(ctx)
	catalog, err := permissions.DefaultCatalog()
	require.NoError(t, err)
	a, b, sibling := s.deps.Seeder.CreateApp(ctx, t), s.deps.Seeder.CreateApp(ctx, t), s.deps.Seeder.CreateApp(ctx, t)
	load := func() []*permissions.CompiledGrant {
		grants, err := s.deps.Client.LoadBindingGrants(ctx, org.ID, principal.ID)
		require.NoError(t, err)
		return grants
	}
	check := func(grants []*permissions.CompiledGrant, a *app.App) bool {
		return catalog.Match(permissions.Check{Operation: permissions.AppInspect, Grants: grants, Target: permissions.Target{
			ResolvedTarget: permissions.ResolvedTarget{Scope: permissions.Scope{Kind: permissions.KindApp, OrgID: org.ID, ID: a.ID}, AppID: a.ID},
		}}).Matched
	}
	require.Empty(t, load())
	first := app.RoleBinding{OrgID: org.ID, PrincipalType: app.BindingPrincipalAccount, PrincipalID: principal.ID,
		RoleID: ids[roles.AppReader], ScopeKind: permissions.KindApp, ScopeID: a.ID, Source: app.BindingSourceCustomer}
	require.NoError(t, db.Create(&first).Error)
	require.Equal(t, principal.ID, first.CreatedByID)
	second := first
	second.ID, second.ScopeID = "", b.ID
	require.NoError(t, db.Create(&second).Error)
	duplicate := first
	duplicate.ID, duplicate.Source = "", app.BindingSourceBackfill
	require.Error(t, db.Create(&duplicate).Error)
	grants := load()
	require.Len(t, grants, 2)
	require.True(t, check(grants, a))
	require.True(t, check(grants, b))
	require.False(t, check(grants, sibling))
	scopes, err := catalog.QueryScopes(permissions.AppInspect, permissions.KindApp, org.ID, grants)
	require.NoError(t, err)
	repeated, err := catalog.QueryScopes(permissions.AppInspect, permissions.KindApp, org.ID, load())
	require.NoError(t, err)
	require.Equal(t, scopes, repeated)
	wrongOrg := s.deps.Seeder.CreateOrg(ctx, t)
	foreign, err := s.deps.Client.LoadBindingGrants(ctx, wrongOrg.ID, principal.ID)
	require.NoError(t, err)
	require.Empty(t, foreign)
	other := s.deps.Seeder.CreateAccount(ctx, t)
	foreign, err = s.deps.Client.LoadBindingGrants(ctx, org.ID, other.ID)
	require.NoError(t, err)
	require.Empty(t, foreign)
	require.NoError(t, db.Delete(&first).Error)
	require.False(t, check(load(), a))
	require.True(t, check(load(), b))
	require.NoError(t, db.Delete(a).Error)
	require.NoError(t, db.Delete(b).Error)
	require.False(t, check(load(), b))
	var retained app.RoleBinding
	require.NoError(t, db.Where(app.RoleBinding{ID: second.ID}).Take(&retained).Error)
	require.NoError(t, db.Unscoped().Model(a).UpdateColumn("deleted_at", 0).Error)
	require.NoError(t, db.Unscoped().Model(b).UpdateColumn("deleted_at", 0).Error)
	require.False(t, check(load(), a))
	require.True(t, check(load(), b))
	m := dbmigrations.New(dbmigrations.Params{
		Models: []any{&app.RoleBinding{}}, DB: db, MigrationsDB: db,
		Opts: dbmigrations.NewOpts(), L: zap.NewNop(),
	})
	for range 2 {
		require.NoError(t, m.Exec(ctx))
		require.False(t, check(load(), a))
		require.True(t, check(load(), b))
	}
	first.ID, first.DeletedAt = "", 0
	require.NoError(t, db.Create(&first).Error)
	require.NoError(t, db.Delete(&first).Error)
	var rows int64
	require.NoError(t, db.Unscoped().Model(&app.RoleBinding{}).Where(app.RoleBinding{OrgID: org.ID, PrincipalID: principal.ID}).Count(&rows).Error)
	require.EqualValues(t, 3, rows)
	wildcard := second
	wildcard.ID, wildcard.ScopeID = "", "*"
	require.NoError(t, db.Create(&wildcard).Error)
	future := s.deps.Seeder.CreateApp(ctx, t)
	require.True(t, check(load(), future))
	require.NoError(t, db.Delete(&wildcard).Error)
	require.False(t, check(load(), future))
	require.True(t, check(load(), b))
}

func (s *EnsureStackInstallRoleTestSuite) TestStandardRoleDefinitions() {
	t := s.T()
	ctx, principal := s.deps.Seeder.EnsureAccount(context.Background(), t)
	ctx, org := s.deps.Seeder.EnsureOrg(ctx, t)
	db := s.deps.DB.WithContext(ctx)
	_, err := s.deps.Client.StandardRole(ctx, org.ID, roles.AppReader)
	require.ErrorIs(t, err, gorm.ErrRecordNotFound)
	results := make(chan error, 2)
	for range 2 {
		go func() { results <- s.deps.Client.EnsureStandardRoles(ctx, org.ID) }()
	}
	for range 2 {
		require.NoError(t, <-results)
	}
	var before, after []app.RoleDefinition
	require.NoError(t, db.Where(app.RoleDefinition{OrgID: org.ID}).Order("id").Find(&before).Error)
	require.Len(t, before, len(roles.Definitions()))
	for _, definition := range before {
		require.True(t, definition.Managed)
	}
	require.NoError(t, s.deps.Client.EnsureStandardRoles(ctx, org.ID))
	require.NoError(t, db.Where(app.RoleDefinition{OrgID: org.ID}).Order("id").Find(&after).Error)
	require.Equal(t, before, after)
	var count int64
	require.NoError(t, db.Model(&app.RoleBinding{}).Where(app.RoleBinding{OrgID: org.ID}).Count(&count).Error)
	require.Zero(t, count)
	definition, err := s.deps.Client.StandardRole(ctx, org.ID, roles.AppReader)
	require.NoError(t, err)
	require.False(t, definition.WorkloadOnly)
	runner, err := s.deps.Client.StandardRole(ctx, org.ID, roles.Runner)
	require.NoError(t, err)
	require.True(t, runner.Managed)
	require.True(t, runner.WorkloadOnly)
	foreign := s.deps.Seeder.CreateOrg(ctx, t)
	foreignIDs := s.standardRoleIDs(ctx, foreign.ID)
	require.NotEqual(t, definition.ID, foreignIDs[roles.AppReader])
	binding := app.RoleBinding{OrgID: org.ID, PrincipalType: app.BindingPrincipalAccount, PrincipalID: principal.ID,
		RoleID: definition.ID, ScopeKind: permissions.KindOrg, ScopeID: org.ID, Source: app.BindingSourceCustomer}
	require.NoError(t, db.Create(&binding).Error)
	require.Error(t, db.Model(definition).Update("title", "Changed").Error)
	require.Error(t, db.Model(definition).Update("managed", false).Error)
	require.Error(t, db.Delete(definition).Error)
	unchanged, err := s.deps.Client.StandardRole(ctx, org.ID, roles.AppReader)
	require.NoError(t, err)
	require.Equal(t, definition, unchanged)
	require.NoError(t, db.Model(definition).UpdateColumn("managed", false).Error)
	_, err = s.deps.Client.StandardRole(ctx, org.ID, roles.AppReader)
	require.ErrorContains(t, err, "cannot claim a standard key")
	require.ErrorContains(t, s.deps.Client.EnsureStandardRoles(ctx, org.ID), "explicit data migration")
	invalidGrants, err := s.deps.Client.LoadBindingGrants(ctx, org.ID, principal.ID)
	require.NoError(t, err)
	require.Empty(t, invalidGrants)
	require.NoError(t, db.Model(definition).UpdateColumn("managed", true).Error)
	definition.Permissions = []permissions.PermissionRef{permissions.AppInspect.Ref()}
	require.NoError(t, db.Session(&gorm.Session{SkipHooks: true}).Model(definition).Select("permissions").Updates(definition).Error)
	grants, err := s.deps.Client.LoadBindingGrants(ctx, org.ID, principal.ID)
	require.NoError(t, err)
	require.Len(t, grants, 1)
	require.Equal(t, []permissions.OperationID{permissions.AppInspect}, grants[0].Operations())
	require.ErrorContains(t, s.deps.Client.EnsureStandardRoles(ctx, org.ID), "explicit data migration")
	persisted, err := s.deps.Client.StandardRole(ctx, org.ID, roles.AppReader)
	require.NoError(t, err)
	require.Equal(t, definition.ID, persisted.ID)
	require.Equal(t, definition.Permissions, persisted.Permissions)
	require.NoError(t, db.Where(app.RoleBinding{ID: binding.ID}).Take(&app.RoleBinding{}).Error)
	template, err := roles.Lookup(roles.AppReader)
	require.NoError(t, err)
	definition.Permissions = template.Permissions
	require.NoError(t, db.Session(&gorm.Session{SkipHooks: true}).Model(definition).Select("permissions").Updates(definition).Error)
	require.NoError(t, db.Delete(&binding).Error)
	require.NoError(t, s.deps.Client.EnsureStandardRoles(ctx, org.ID))
	grants, err = s.deps.Client.LoadBindingGrants(ctx, org.ID, principal.ID)
	require.NoError(t, err)
	require.Empty(t, grants)
	require.NoError(t, db.Model(definition).UpdateColumn("deleted_at", time.Now().Unix()).Error)
	require.ErrorContains(t, s.deps.Client.EnsureStandardRoles(ctx, org.ID), "explicit data migration")
	_, err = s.deps.Client.StandardRole(ctx, org.ID, roles.AppReader)
	require.ErrorIs(t, err, gorm.ErrRecordNotFound)
	duplicate := *definition
	duplicate.ID, duplicate.DeletedAt = "", 0
	require.Error(t, db.Create(&duplicate).Error)
}

func (s *EnsureStackInstallRoleTestSuite) TestCustomRoleDefinitions() {
	t := s.T()
	ctx, principal := s.deps.Seeder.EnsureAccount(context.Background(), t)
	ctx, org := s.deps.Seeder.EnsureOrg(ctx, t)
	db := s.deps.DB.WithContext(ctx)
	ids := s.standardRoleIDs(ctx, org.ID)
	first := s.deps.Seeder.CreateApp(ctx, t)
	second := s.deps.Seeder.CreateApp(ctx, t)
	var customIDs []string
	for _, tc := range []struct {
		appID     string
		operation permissions.OperationID
	}{
		{first.ID, permissions.AppInspect},
		{second.ID, permissions.AppUpdate},
	} {
		definition := app.RoleDefinition{OrgID: org.ID, Title: "Custom role",
			Permissions: []permissions.PermissionRef{tc.operation.Ref()}, Scopes: []permissions.ResourceKind{permissions.KindApp}}
		require.NoError(t, db.Create(&definition).Error)
		var stored app.RoleDefinition
		require.NoError(t, db.Where(app.RoleDefinition{ID: definition.ID}).Take(&stored).Error)
		require.Nil(t, stored.SystemKey)
		require.False(t, stored.Managed)
		require.False(t, stored.WorkloadOnly)
		customIDs = append(customIDs, stored.ID)
		binding := app.RoleBinding{OrgID: org.ID, PrincipalType: app.BindingPrincipalAccount, PrincipalID: principal.ID,
			RoleID: stored.ID, ScopeKind: permissions.KindApp, ScopeID: tc.appID, Source: app.BindingSourceCustomer}
		require.NoError(t, db.Create(&binding).Error)
		require.Error(t, db.Model(&stored).Update("title", "Changed").Error)
		require.Error(t, db.Delete(&stored).Error)
	}
	require.NotEqual(t, customIDs[0], customIDs[1])
	require.NoError(t, s.deps.Client.EnsureStandardRoles(ctx, org.ID))
	standard := app.RoleBinding{OrgID: org.ID, PrincipalType: app.BindingPrincipalAccount, PrincipalID: principal.ID,
		RoleID: ids[roles.InstallReader], ScopeKind: permissions.KindApp, ScopeID: first.ID, Source: app.BindingSourceCustomer}
	require.NoError(t, db.Create(&standard).Error)
	grants, err := s.deps.Client.LoadBindingGrants(ctx, org.ID, principal.ID)
	require.NoError(t, err)
	require.Len(t, grants, 3)
	catalog, err := permissions.DefaultCatalog()
	require.NoError(t, err)
	for name, tc := range map[string]struct {
		appID     string
		operation permissions.OperationID
		allowed   bool
	}{
		"inspect first":         {first.ID, permissions.AppInspect, true},
		"cannot inspect second": {second.ID, permissions.AppInspect, false},
		"update second":         {second.ID, permissions.AppUpdate, true},
		"cannot update first":   {first.ID, permissions.AppUpdate, false},
	} {
		s.Run(name, func() {
			require.Equal(s.T(), tc.allowed, catalog.Match(permissions.Check{Grants: grants, Operation: tc.operation,
				Target: permissions.Target{ResolvedTarget: permissions.ResolvedTarget{
					Scope: permissions.Scope{Kind: permissions.KindApp, ID: tc.appID, OrgID: org.ID}, AppID: tc.appID}}}).Matched)
		})
	}
	foreign := s.deps.Seeder.CreateOrg(ctx, t)
	foreignBinding := app.RoleBinding{OrgID: foreign.ID, PrincipalType: app.BindingPrincipalAccount, PrincipalID: principal.ID,
		RoleID: customIDs[0], ScopeKind: permissions.KindApp, ScopeID: "*", Source: app.BindingSourceCustomer}
	require.ErrorIs(t, db.Create(&foreignBinding).Error, gorm.ErrRecordNotFound)
	for name, definition := range map[string]app.RoleDefinition{
		"custom standard key":          {SystemKey: generics.ToPtr(roles.AppReader)},
		"custom empty key":             {SystemKey: generics.ToPtr(roles.Key(""))},
		"custom workload":              {WorkloadOnly: true},
		"managed without key":          {Managed: true},
		"unknown managed key":          {Managed: true, SystemKey: generics.ToPtr(roles.Key("unknown"))},
		"changed standard eligibility": {Managed: true, SystemKey: generics.ToPtr(roles.Runner)},
		"unknown permission":           {Permissions: []permissions.PermissionRef{permissions.OperationID("unknown").Ref()}},
		"incompatible scope":           {Scopes: []permissions.ResourceKind{permissions.KindInstall}},
	} {
		s.Run(name, func() {
			definition.OrgID, definition.Title = org.ID, "Invalid role"
			if definition.Permissions == nil {
				definition.Permissions = []permissions.PermissionRef{permissions.AppInspect.Ref()}
			}
			if definition.Scopes == nil {
				definition.Scopes = []permissions.ResourceKind{permissions.KindApp}
			}
			require.Error(s.T(), db.Create(&definition).Error)
		})
	}
	spoof := app.RoleDefinition{ID: ids[roles.OrgAdmin], Managed: false}
	require.Error(t, db.Model(&spoof).Select("managed").Updates(&spoof).Error)
}

func (s *EnsureStackInstallRoleTestSuite) TestNativeBindingFailures() {
	for name, tc := range map[string]struct {
		field   string
		value   any
		deleted string
	}{
		"unknown role beside a valid grant":  {field: "role_id", value: domains.NewRoleID()},
		"empty role beside a valid grant":    {field: "role_id", value: ""},
		"deleted role beside a valid grant":  {deleted: "role"},
		"foreign role beside a valid grant":  {deleted: "foreign-role"},
		"invalid scope beside a valid grant": {field: "scope_kind", value: "unknown_scope"},
		"missing scope beside a valid grant": {field: "scope_id", value: domains.NewAppID()},
		"empty scope beside a valid grant":   {field: "scope_id", value: ""},
		"deleted scope beside a valid grant": {deleted: "app"},
		"deleted principal":                  {deleted: "account"},
		"deleted org":                        {deleted: "org"},
		"cross-org scope":                    {deleted: "foreign"},
	} {
		s.Run(name, func() {
			t := s.T()
			ctx, principal := s.deps.Seeder.EnsureAccount(context.Background(), t)
			ctx, org := s.deps.Seeder.EnsureOrg(ctx, t)
			ids := s.standardRoleIDs(ctx, org.ID)
			db := s.deps.DB.WithContext(ctx)
			a := s.deps.Seeder.CreateApp(ctx, t)
			good := app.RoleBinding{OrgID: org.ID, PrincipalType: app.BindingPrincipalAccount, PrincipalID: principal.ID,
				RoleID: ids[roles.OrgReader], ScopeKind: permissions.KindOrg, ScopeID: org.ID, Source: app.BindingSourceCustomer}
			require.NoError(t, db.Create(&good).Error)
			bad := app.RoleBinding{OrgID: org.ID, PrincipalType: app.BindingPrincipalAccount, PrincipalID: principal.ID,
				RoleID: ids[roles.AppReader], ScopeKind: permissions.KindApp, ScopeID: a.ID, Source: app.BindingSourceCustomer}
			require.NoError(t, db.Create(&bad).Error)
			grants, err := s.deps.Client.LoadBindingGrants(ctx, org.ID, principal.ID)
			require.NoError(t, err)
			require.Len(t, grants, 2)
			if tc.field != "" {
				require.NoError(t, db.Model(&bad).UpdateColumn(tc.field, tc.value).Error)
			}
			switch tc.deleted {
			case "role":
				require.NoError(t, db.Model(&app.RoleDefinition{}).Where(app.RoleDefinition{ID: bad.RoleID}).UpdateColumn("deleted_at", time.Now().Unix()).Error)
			case "foreign-role":
				foreign := s.deps.Seeder.CreateOrg(ctx, t)
				foreignID := s.standardRoleIDs(ctx, foreign.ID)[roles.AppReader]
				require.NoError(t, db.Model(&bad).UpdateColumn("role_id", foreignID).Error)
			case "app":
				require.NoError(t, db.Delete(a).Error)
			case "account":
				require.NoError(t, db.Delete(principal).Error)
			case "org":
				require.NoError(t, db.Delete(org).Error)
			case "foreign":
				foreign := s.deps.Seeder.CreateOrg(ctx, t)
				require.NoError(t, db.Model(a).UpdateColumn("org_id", foreign.ID).Error)
			}
			grants, err = s.deps.Client.LoadBindingGrants(ctx, org.ID, principal.ID)
			if tc.deleted == "account" || tc.deleted == "org" {
				require.Error(t, err)
				require.Nil(t, grants)
			} else {
				require.NoError(t, err)
				require.Len(t, grants, 1)
				require.NoError(t, db.Delete(&bad).Error)
				grants, err = s.deps.Client.LoadBindingGrants(ctx, org.ID, principal.ID)
				require.NoError(t, err)
				require.Len(t, grants, 1)
			}
		})
	}
}

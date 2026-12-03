package authz_test

import (
	"context"
	"strings"
	"time"

	"github.com/go-playground/validator/v10"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/pkg/generics"
	"github.com/nuonco/nuon/pkg/metrics"
	"github.com/nuonco/nuon/pkg/shortid/domains"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/migration"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/roles"
	dbmigrations "github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/plugins/migrations"
)

func (s *EnsureStackInstallRoleTestSuite) TestOfflineConversionPreservesAuthorityAndRevocation() {
	for name, tc := range map[string]struct {
		roleType app.RoleType
		verb     string
		key      roles.Key
		service  bool
	}{
		"human admin":    {app.RoleTypeOrgAdmin, "all", roles.OrgAdmin, false},
		"human reader":   {app.RoleTypeOrgReadOnly, "read", roles.OrgReader, false},
		"service admin":  {app.RoleTypeOrgAdmin, "all", roles.OrgAdmin, true},
		"service reader": {app.RoleTypeOrgReadOnly, "read", roles.OrgReader, true},
	} {
		s.Run(name, func() {
			t := s.T()
			ctx, principal := s.deps.Seeder.EnsureAccount(context.Background(), t)
			ctx, org := s.deps.Seeder.EnsureOrg(ctx, t)
			if tc.service {
				principal = s.deps.Seeder.CreateServiceAccount(ctx, t, domains.NewAccountID())
			}
			db := s.deps.DB.WithContext(ctx)
			for range 2 {
				role := app.Role{OrgID: generics.NewNullString(org.ID), RoleType: tc.roleType, Version: 1,
					Policies: []app.Policy{{OrgID: generics.NewNullString(org.ID), Permissions: pgtype.Hstore{org.ID: &tc.verb}}}}
				require.NoError(t, db.Create(&role).Error)
				require.NoError(t, db.Create(&app.AccountRole{AccountID: principal.ID, RoleID: role.ID, OrgID: role.OrgID}).Error)
			}
			token := app.Token{AccountID: principal.ID, CreatedByID: principal.ID, Token: "fixture-" + domains.NewAccountID(),
				ExpiresAt: time.Now().Add(time.Hour), IssuedAt: time.Now(), Issuer: "example.com"}
			require.NoError(t, db.Create(&token).Error)
			var tokenBefore app.Token
			require.NoError(t, db.Where(app.Token{ID: token.ID}).Take(&tokenBefore).Error)
			var legacyBefore, legacyAfter []app.AccountRole
			require.NoError(t, db.Where(app.AccountRole{AccountID: principal.ID}).Order("id").Find(&legacyBefore).Error)
			result, err := migration.ConvertAccounts(context.Background(), db, []string{principal.ID})
			require.NoError(t, err)
			require.Empty(t, result.Skips)
			require.EqualValues(t, 1, result.Created)
			var bindings []app.RoleBinding
			require.NoError(t, db.Where(app.RoleBinding{OrgID: org.ID}).Find(&bindings).Error)
			require.Len(t, bindings, 1, "equivalent legacy roles produce one binding")
			definition, err := s.deps.Client.StandardRole(ctx, org.ID, tc.key)
			require.NoError(t, err)
			require.Equal(t, definition.ID, bindings[0].RoleID)
			require.Equal(t, principal.ID, bindings[0].PrincipalID)
			require.Equal(t, permissions.KindOrg, bindings[0].ScopeKind)
			require.Equal(t, org.ID, bindings[0].ScopeID)
			require.Equal(t, app.BindingSourceBackfill, bindings[0].Source)
			grants, err := s.deps.Client.LoadBindingGrants(ctx, org.ID, principal.ID)
			require.NoError(t, err)
			catalog, err := permissions.DefaultCatalog()
			require.NoError(t, err)
			target := permissions.Target{ResolvedTarget: permissions.ResolvedTarget{Scope: permissions.Scope{Kind: permissions.KindOrg, OrgID: org.ID, ID: org.ID}}}
			require.True(t, catalog.Match(permissions.Check{Operation: permissions.OrgInspect, Grants: grants, Target: target}).Matched)
			require.Equal(t, tc.key == roles.OrgAdmin, catalog.Match(permissions.Check{Operation: permissions.OrgUpdate, Grants: grants, Target: target}).Matched)
			require.NoError(t, db.Where(app.AccountRole{AccountID: principal.ID}).Order("id").Find(&legacyAfter).Error)
			require.Equal(t, legacyBefore, legacyAfter, "legacy evidence must remain unchanged")
			var tokenAfter app.Token
			require.NoError(t, db.Where(app.Token{ID: token.ID}).Take(&tokenAfter).Error)
			require.Equal(t, tokenBefore, tokenAfter)
			result, err = migration.ConvertAccounts(ctx, db, []string{principal.ID})
			require.NoError(t, err)
			require.Zero(t, result.Created, "reruns leave existing bindings untouched")
			require.Equal(t, 2, result.Existing)
			var repeated []app.RoleBinding
			require.NoError(t, db.Where(app.RoleBinding{OrgID: org.ID}).Find(&repeated).Error)
			require.Equal(t, bindings, repeated)
			require.NoError(t, db.Delete(&bindings[0]).Error)
			result, err = migration.ConvertAccounts(ctx, db, []string{principal.ID})
			require.NoError(t, err)
			require.Zero(t, result.Created)
			require.Len(t, result.Skips, 2, "each duplicate legacy assignment reports the revoked native binding")
			grants, err = s.deps.Client.LoadBindingGrants(ctx, org.ID, principal.ID)
			require.NoError(t, err)
			require.Empty(t, grants)
			require.NoError(t, db.Unscoped().Where(app.RoleBinding{OrgID: org.ID}).Find(&repeated).Error)
			require.Len(t, repeated, 1)
			require.NotZero(t, repeated[0].DeletedAt)
			_, newcomer := s.deps.Seeder.EnsureAccount(context.Background(), t)
			var legacy app.AccountRole
			require.NoError(t, db.Where(app.AccountRole{AccountID: principal.ID}).Take(&legacy).Error)
			require.NoError(t, db.Create(&app.AccountRole{AccountID: newcomer.ID, RoleID: legacy.RoleID, OrgID: legacy.OrgID}).Error)
			result, err = migration.ConvertAccounts(ctx, db, []string{principal.ID, newcomer.ID})
			require.NoError(t, err)
			require.EqualValues(t, 1, result.Created)
			grants, err = s.deps.Client.LoadBindingGrants(ctx, org.ID, principal.ID)
			require.NoError(t, err)
			require.Empty(t, grants, "regrouping batches must preserve prior revocations")
			grants, err = s.deps.Client.LoadBindingGrants(ctx, org.ID, newcomer.ID)
			require.NoError(t, err)
			require.Len(t, grants, 1)
		})
	}
}

func (s *EnsureStackInstallRoleTestSuite) TestOfflineConversionSkipsUnconvertibleAssignments() {
	for name, tc := range map[string]struct {
		conflict string
		reason   string
	}{
		"modified policy":        {"policy", "modified_customer_policy"},
		"live native binding":    {"binding", ""},
		"revoked native binding": {"revoked", "revoked_native_binding"},
		"definition drift":       {"definition", "explicit data migration"},
		"definition permissions": {"definition_permissions", "explicit data migration"},
		"definition malformed":   {"definition_malformed", "explicit data migration"},
		"definition revoked":     {"definition_revoked", "explicit data migration"},
	} {
		s.Run(name, func() {
			t := s.T()
			ctx, principal := s.deps.Seeder.EnsureAccount(context.Background(), t)
			ctx, org := s.deps.Seeder.EnsureOrg(ctx, t)
			db := s.deps.DB.WithContext(ctx)
			role := app.Role{OrgID: generics.NewNullString(org.ID), RoleType: app.RoleTypeOrgAdmin, Version: 1,
				Policies: []app.Policy{{OrgID: generics.NewNullString(org.ID), Permissions: pgtype.Hstore{org.ID: generics.ToPtr("all")}}}}
			require.NoError(t, db.Create(&role).Error)
			require.NoError(t, db.Create(&app.AccountRole{AccountID: principal.ID, RoleID: role.ID, OrgID: role.OrgID}).Error)
			// Definition drift must not block another role in the same org.
			_, bystander := s.deps.Seeder.EnsureAccount(context.Background(), t)
			bystanderOrg := org
			if !strings.HasPrefix(tc.conflict, "definition") {
				bystanderOrg = s.deps.Seeder.CreateOrg(ctx, t)
			}
			bystanderRole := app.Role{OrgID: generics.NewNullString(bystanderOrg.ID), RoleType: app.RoleTypeOrgReadOnly, Version: 1,
				Policies: []app.Policy{{OrgID: generics.NewNullString(bystanderOrg.ID), Permissions: pgtype.Hstore{bystanderOrg.ID: generics.ToPtr("read")}}}}
			require.NoError(t, db.Create(&bystanderRole).Error)
			require.NoError(t, db.Create(&app.AccountRole{AccountID: bystander.ID, RoleID: bystanderRole.ID, OrgID: bystanderRole.OrgID}).Error)
			ids := s.standardRoleIDs(ctx, org.ID)
			s.standardRoleIDs(ctx, bystanderOrg.ID)
			switch tc.conflict {
			case "policy":
				require.NoError(t, db.Model(&role.Policies[0]).UpdateColumn("permissions", pgtype.Hstore{org.ID: generics.ToPtr("read")}).Error)
			case "binding", "revoked", "definition", "definition_permissions", "definition_malformed", "definition_revoked":
				if strings.HasPrefix(tc.conflict, "definition") {
					column, value := "managed", any(false)
					switch tc.conflict {
					case "definition_permissions":
						column, value = "permissions", gorm.Expr("?::jsonb", `["org:read"]`)
					case "definition_malformed":
						column, value = "permissions", gorm.Expr("?::jsonb", `{}`)
					case "definition_revoked":
						column, value = "deleted_at", time.Now().Unix()
					}
					require.NoError(t, db.Model(&app.RoleDefinition{}).Where(app.RoleDefinition{ID: ids[roles.OrgAdmin]}).UpdateColumn(column, value).Error)
					break
				}
				binding := app.RoleBinding{OrgID: org.ID, PrincipalType: app.BindingPrincipalAccount, PrincipalID: principal.ID,
					RoleID: ids[roles.OrgAdmin], ScopeKind: permissions.KindOrg, ScopeID: org.ID, Source: app.BindingSourceCustomer}
				require.NoError(t, db.Create(&binding).Error)
				if tc.conflict == "revoked" {
					require.NoError(t, db.Delete(&binding).Error)
				}
			}
			var bindingsBefore, bindingsAfter []app.RoleBinding
			var definitionsBefore, definitionsAfter []map[string]any
			require.NoError(t, db.Unscoped().Where(app.RoleBinding{OrgID: org.ID}).Order("id").Find(&bindingsBefore).Error)
			require.NoError(t, db.Table("role_definitions").Where(app.RoleDefinition{OrgID: org.ID}).Order("id").Find(&definitionsBefore).Error)
			result, err := migration.ConvertAccounts(ctx, db, []string{principal.ID, bystander.ID})
			require.NoError(t, err)
			require.EqualValues(t, 1, result.Created, "only the bystander converts")
			if tc.reason == "" {
				require.Empty(t, result.Skips)
			} else {
				require.NotEmpty(t, result.Skips)
				var reasons []string
				for _, skip := range result.Skips {
					require.Equal(t, principal.ID, skip.AccountID)
					reasons = append(reasons, skip.Reason)
				}
				require.Contains(t, strings.Join(reasons, " "), tc.reason)
			}
			require.NoError(t, db.Unscoped().Where(app.RoleBinding{OrgID: org.ID}).Order("id").Find(&bindingsAfter).Error)
			require.NoError(t, db.Table("role_definitions").Where(app.RoleDefinition{OrgID: org.ID}).Order("id").Find(&definitionsAfter).Error)
			if strings.HasPrefix(tc.conflict, "definition") {
				require.Len(t, bindingsAfter, 1)
				require.Equal(t, bystander.ID, bindingsAfter[0].PrincipalID)
			} else {
				require.Equal(t, bindingsBefore, bindingsAfter)
			}
			require.Equal(t, definitionsBefore, definitionsAfter)
			grants, err := s.deps.Client.LoadBindingGrants(ctx, bystanderOrg.ID, bystander.ID)
			require.NoError(t, err)
			require.Len(t, grants, 1)
			if tc.conflict == "policy" {
				require.NoError(t, db.Model(&role.Policies[0]).UpdateColumn("permissions", pgtype.Hstore{org.ID: generics.ToPtr("all")}).Error)
				result, err := migration.ConvertAccounts(ctx, db, []string{principal.ID, bystander.ID})
				require.NoError(t, err)
				require.Empty(t, result.Skips)
				require.EqualValues(t, 1, result.Created, "a corrected source converts on rerun without duplicating the bystander")
			}
		})
	}
}

func (s *EnsureStackInstallRoleTestSuite) TestOfflineConversionIsolatesAssignmentErrors() {
	for name, tc := range map[string]struct {
		document   string
		deletedOrg bool
		badVerb    bool
		skipped    bool
	}{
		"deleted org document":       {document: `{"kind":"bundle","binding_kind":"org","permissions":["org.read","org.write"]}`, deletedOrg: true},
		"deleted org runner API":     {document: `{"kind":"bundle","binding_kind":"org","api":"runner","permissions":["org.read","org.write"]}`, deletedOrg: true},
		"malformed legacy verb":      {badVerb: true, skipped: true},
		"malformed document":         {document: `{"kind":"unexpected"}`, skipped: true},
		"other org runner API admin": {document: `{"kind":"bundle","binding_kind":"org","api":"runner","permissions":["org.read","org.write"]}`, skipped: true},
	} {
		s.Run(name, func() {
			t := s.T()
			ctx, principal := s.deps.Seeder.EnsureAccount(context.Background(), t)
			ctx, org := s.deps.Seeder.EnsureOrg(ctx, t)
			other := s.deps.Seeder.CreateOrg(ctx, t)
			db := s.deps.DB.WithContext(ctx)
			for _, orgID := range []string{org.ID, other.ID} {
				role := app.Role{OrgID: generics.NewNullString(orgID), RoleType: app.RoleTypeOrgAdmin, Version: 1,
					Policies: []app.Policy{{OrgID: generics.NewNullString(orgID), Permissions: pgtype.Hstore{orgID: generics.ToPtr("all")}}}}
				require.NoError(t, db.Create(&role).Error)
				require.NoError(t, db.Create(&app.AccountRole{AccountID: principal.ID, RoleID: role.ID, OrgID: role.OrgID}).Error)
				if orgID != other.ID {
					continue
				}
				if tc.document != "" {
					require.NoError(t, db.Model(&role.Policies[0]).UpdateColumns(map[string]any{
						"permissions": nil, "document": gorm.Expr("?::jsonb", tc.document),
					}).Error)
				}
				if tc.badVerb {
					require.NoError(t, db.Model(&role.Policies[0]).UpdateColumn("permissions", pgtype.Hstore{other.ID: nil}).Error)
				}
			}
			if tc.deletedOrg {
				require.NoError(t, db.Delete(other).Error)
			}
			result, err := migration.ConvertAccounts(ctx, db, []string{principal.ID})
			require.NoError(t, err)
			require.EqualValues(t, 1, result.Created, "the other org's assignment never blocks this org's")
			if tc.skipped {
				require.Len(t, result.Skips, 1)
				require.Equal(t, other.ID, result.Skips[0].OrgID)
			} else {
				require.Empty(t, result.Skips, "deleted history is ignored")
			}
			grants, err := s.deps.Client.LoadBindingGrants(ctx, org.ID, principal.ID)
			require.NoError(t, err)
			catalog, err := permissions.DefaultCatalog()
			require.NoError(t, err)
			target := permissions.Target{ResolvedTarget: permissions.ResolvedTarget{Scope: permissions.Scope{Kind: permissions.KindOrg, OrgID: org.ID, ID: org.ID}}}
			require.True(t, catalog.Match(permissions.Check{Operation: permissions.OrgUpdate, Grants: grants, Target: target}).Matched)
		})
	}
}

func (s *EnsureStackInstallRoleTestSuite) TestOfflineConversionSkipsInactiveAssignments() {
	for name, tc := range map[string]struct{ deleted string }{
		"deleted account":    {"account"},
		"deleted role":       {"role"},
		"revoked assignment": {"assignment"},
		"deleted org":        {"org"},
	} {
		s.Run(name, func() {
			t := s.T()
			ctx, principal := s.deps.Seeder.EnsureAccount(context.Background(), t)
			ctx, org := s.deps.Seeder.EnsureOrg(ctx, t)
			db := s.deps.DB.WithContext(ctx)
			role := app.Role{OrgID: generics.NewNullString(org.ID), RoleType: app.RoleTypeOrgAdmin, Version: 1,
				Policies: []app.Policy{{OrgID: generics.NewNullString(org.ID), Permissions: pgtype.Hstore{org.ID: generics.ToPtr("all")}}}}
			require.NoError(t, db.Create(&role).Error)
			assignment := app.AccountRole{AccountID: principal.ID, RoleID: role.ID, OrgID: role.OrgID}
			require.NoError(t, db.Create(&assignment).Error)
			deleted := map[string]any{"account": principal, "role": &role, "assignment": &assignment, "org": org}[tc.deleted]
			require.NoError(t, db.Delete(deleted).Error)
			result, err := migration.ConvertAccounts(ctx, db, []string{principal.ID})
			require.NoError(t, err)
			require.Zero(t, result.Created)
			require.Empty(t, result.Skips, "inactive history is not a skipped grant")
			var bindings int64
			require.NoError(t, db.Unscoped().Model(&app.RoleBinding{}).Where(app.RoleBinding{OrgID: org.ID}).Count(&bindings).Error)
			require.Zero(t, bindings)
		})
	}
}

func (s *EnsureStackInstallRoleTestSuite) TestOfflineConversionInterruptedBatchCanRetry() {
	t := s.T()
	ctx, principal := s.deps.Seeder.EnsureAccount(context.Background(), t)
	ctx, org := s.deps.Seeder.EnsureOrg(ctx, t)
	db := s.deps.DB.WithContext(ctx)
	role := app.Role{OrgID: generics.NewNullString(org.ID), RoleType: app.RoleTypeOrgAdmin, Version: 1,
		Policies: []app.Policy{{OrgID: generics.NewNullString(org.ID), Permissions: pgtype.Hstore{org.ID: generics.ToPtr("all")}}}}
	require.NoError(t, db.Create(&role).Error)
	require.NoError(t, db.Create(&app.AccountRole{AccountID: principal.ID, RoleID: role.ID, OrgID: role.OrgID}).Error)
	_, second := s.deps.Seeder.EnsureAccount(context.Background(), t)
	require.NoError(t, db.Create(&app.AccountRole{AccountID: second.ID, RoleID: role.ID, OrgID: role.OrgID}).Error)
	ids := []string{principal.ID, second.ID}
	mw, err := metrics.New(validator.New(), metrics.WithDisable(true))
	require.NoError(t, err)
	name := "native_conversion_timeout_" + principal.ID
	runner := dbmigrations.New(dbmigrations.Params{DB: db, MigrationsDB: db, L: zap.NewNop(), MW: mw,
		Migrations: []dbmigrations.Migration{{Name: name, Fn: func(ctx context.Context, db *gorm.DB) error {
			_, err := migration.ConvertAccounts(ctx, db, ids)
			return err
		}}}})
	interrupted, cancel := context.WithCancel(ctx)
	defer cancel()
	const callback = "interrupt_native_conversion"
	require.NoError(t, db.Callback().Create().After("gorm:create").Register(callback, func(tx *gorm.DB) {
		if bindings, ok := tx.Statement.Dest.(*[]app.RoleBinding); ok && len(*bindings) != 0 && (*bindings)[0].OrgID == org.ID {
			cancel()
		}
	}))
	t.Cleanup(func() { db.Callback().Create().Remove(callback) })
	require.Error(t, runner.Exec(interrupted))
	require.NoError(t, db.Callback().Create().Remove(callback))
	var bindings, definitions int64
	require.NoError(t, db.Model(&app.RoleBinding{}).Where(app.RoleBinding{OrgID: org.ID}).Count(&bindings).Error)
	require.NoError(t, db.Model(&app.RoleDefinition{}).Where(app.RoleDefinition{OrgID: org.ID}).Count(&definitions).Error)
	require.Zero(t, bindings)
	require.Zero(t, definitions)
	var progress dbmigrations.MigrationModel
	require.NoError(t, db.Where(dbmigrations.MigrationModel{Name: name}).Take(&progress).Error)
	require.Equal(t, dbmigrations.MigrationStatusError, progress.Status)
	require.NotEmpty(t, progress.Error)
	require.NoError(t, runner.Exec(ctx), "failed claims must retry without the stale-claim wait")
	progress = dbmigrations.MigrationModel{}
	require.NoError(t, db.Where(dbmigrations.MigrationModel{Name: name}).Take(&progress).Error)
	require.Equal(t, dbmigrations.MigrationStatusApplied, progress.Status)
	require.Empty(t, progress.Error)
	for _, id := range ids {
		grants, err := s.deps.Client.LoadBindingGrants(ctx, org.ID, id)
		require.NoError(t, err)
		require.Len(t, grants, 1)
	}
}

func (s *EnsureStackInstallRoleTestSuite) TestOfflineConversionMultiOrgAccounts() {
	for name, tc := range map[string]struct {
		service    bool
		deletedOrg bool
	}{
		"human":                    {},
		"service with deleted org": {service: true, deletedOrg: true},
	} {
		s.Run(name, func() {
			t := s.T()
			ctx, principal := s.deps.Seeder.EnsureAccount(context.Background(), t)
			ctx, org := s.deps.Seeder.EnsureOrg(ctx, t)
			other := s.deps.Seeder.CreateOrg(ctx, t)
			if tc.service {
				principal = s.deps.Seeder.CreateServiceAccount(ctx, t, domains.NewAccountID())
			}
			db := s.deps.DB.WithContext(ctx)
			for _, grant := range []struct {
				orgID    string
				roleType app.RoleType
				verb     string
			}{
				{org.ID, app.RoleTypeOrgAdmin, "all"},
				{other.ID, app.RoleTypeOrgReadOnly, "read"},
			} {
				role := app.Role{OrgID: generics.NewNullString(grant.orgID), RoleType: grant.roleType, Version: 1,
					Policies: []app.Policy{{OrgID: generics.NewNullString(grant.orgID), Permissions: pgtype.Hstore{grant.orgID: generics.ToPtr(grant.verb)}}}}
				require.NoError(t, db.Create(&role).Error)
				require.NoError(t, db.Create(&app.AccountRole{AccountID: principal.ID, RoleID: role.ID, OrgID: role.OrgID}).Error)
			}
			if tc.deletedOrg {
				require.NoError(t, db.Delete(other).Error)
			}
			result, err := migration.ConvertAccounts(ctx, db, []string{principal.ID})
			require.NoError(t, err)
			require.Empty(t, result.Skips)
			catalog, err := permissions.DefaultCatalog()
			require.NoError(t, err)
			for _, orgID := range []string{org.ID, other.ID} {
				if tc.deletedOrg && orgID == other.ID {
					var count int64
					require.NoError(t, db.Model(&app.RoleBinding{}).Where(app.RoleBinding{OrgID: orgID, PrincipalID: principal.ID}).Count(&count).Error)
					require.Zero(t, count)
					continue
				}
				grants, err := s.deps.Client.LoadBindingGrants(ctx, orgID, principal.ID)
				require.NoError(t, err)
				target := permissions.Target{ResolvedTarget: permissions.ResolvedTarget{Scope: permissions.Scope{Kind: permissions.KindOrg, OrgID: orgID, ID: orgID}}}
				require.True(t, catalog.Match(permissions.Check{Operation: permissions.OrgInspect, Grants: grants, Target: target}).Matched)
				require.Equal(t, orgID == org.ID, catalog.Match(permissions.Check{Operation: permissions.OrgUpdate, Grants: grants, Target: target}).Matched)
			}
		})
	}
}

func (s *EnsureStackInstallRoleTestSuite) TestOfflineConversionRunsPastUnconvertibleHistory() {
	t := s.T()
	ctx, human := s.deps.Seeder.EnsureAccount(context.Background(), t)
	ctx, org := s.deps.Seeder.EnsureOrg(ctx, t)
	empty := s.deps.Seeder.CreateOrg(ctx, t)
	db := s.deps.DB.WithContext(ctx)
	template, err := roles.Lookup(roles.LogStream)
	require.NoError(t, err)
	drifted := app.RoleDefinition{OrgID: org.ID, SystemKey: &template.Key, Title: template.Title,
		Description: template.Description, Permissions: template.Permissions, Scopes: template.Scopes, Managed: true, WorkloadOnly: template.WorkloadOnly}
	require.NoError(t, db.Create(&drifted).Error)
	require.NoError(t, db.Model(&drifted).UpdateColumn("permissions", gorm.Expr("?::jsonb", `{}`)).Error)
	grant := func(accountID string, roleType app.RoleType, version int, permissions pgtype.Hstore) app.AccountRole {
		role := app.Role{OrgID: generics.NewNullString(org.ID), RoleType: roleType, Version: version,
			Policies: []app.Policy{{OrgID: generics.NewNullString(org.ID), Permissions: permissions}}}
		require.NoError(t, db.Create(&role).Error)
		assignment := app.AccountRole{AccountID: accountID, RoleID: role.ID, OrgID: role.OrgID}
		require.NoError(t, db.Create(&assignment).Error)
		return assignment
	}
	admin := grant(human.ID, app.RoleTypeOrgAdmin, 1, pgtype.Hstore{org.ID: generics.ToPtr("all")})
	installer := s.deps.Seeder.CreateServiceAccount(ctx, t, domains.NewAccountID())
	unsupported := grant(installer.ID, app.RoleTypeHostedInstaller, 1, pgtype.Hstore{org.ID: generics.ToPtr("all")})
	// A job account whose job no longer exists, like most historical job credentials.
	job := s.deps.Seeder.CreateServiceAccount(ctx, t, domains.NewRunnerJobID())
	jobAssignment := grant(job.ID, app.RoleTypeRunnerJob, 2, pgtype.Hstore{"api": generics.ToPtr("runner"),
		permissions.Object(org.ID, permissions.KindRunnerJob, job.Subject): generics.ToPtr("all")})

	require.NoError(t, migration.Convert(ctx, db, zap.NewNop()))
	_, err = s.deps.Client.StandardRole(ctx, empty.ID, roles.OrgAdmin)
	require.NoError(t, err, "orgs without assignments still receive standard definitions")
	var definitionCount int64
	require.NoError(t, db.Model(&app.RoleDefinition{}).Where(app.RoleDefinition{OrgID: org.ID}).Count(&definitionCount).Error)
	require.EqualValues(t, len(roles.Definitions()), definitionCount, "missing roles are seeded despite existing drift")
	var storedPermissions string
	require.NoError(t, db.Model(&app.RoleDefinition{}).Select("permissions::text").Where(app.RoleDefinition{ID: drifted.ID}).Scan(&storedPermissions).Error)
	require.Equal(t, "{}", storedPermissions, "drift is not repaired implicitly")
	var converted []app.RoleBinding
	require.NoError(t, db.Unscoped().Where(map[string]any{"principal_id": []string{human.ID, installer.ID, job.ID}}).Find(&converted).Error)
	require.Len(t, converted, 1)
	require.Equal(t, human.ID, converted[0].PrincipalID)
	for _, assignment := range []app.AccountRole{admin, unsupported, jobAssignment} {
		require.NoError(t, db.Where(app.AccountRole{ID: assignment.ID}).Take(&app.AccountRole{}).Error, "legacy evidence is retained")
	}

	require.NoError(t, db.Delete(&converted[0]).Error)
	require.NoError(t, migration.Convert(ctx, db, zap.NewNop()), "reruns are safe")
	var after []app.RoleBinding
	require.NoError(t, db.Unscoped().Where(map[string]any{"principal_id": []string{human.ID, installer.ID, job.ID}}).Find(&after).Error)
	require.Len(t, after, 1)
	require.NotZero(t, after[0].DeletedAt, "a rerun does not recreate a revoked binding")
}

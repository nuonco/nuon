package authz_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/pkg/generics"
	"github.com/nuonco/nuon/pkg/shortid/domains"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/account"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/migration"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/roles"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/plugins"
)

// historicalAccount keeps the legacy comparison independent of native runtime loading.
func (s *AuthzIntegrationTestSuite) historicalAccount(ctx context.Context, accountID string) *app.Account {
	var acct app.Account
	require.NoError(s.T(), s.deps.DB.WithContext(ctx).
		Preload("Roles.Org").Preload("Roles.Policies").
		Where(app.Account{ID: accountID}).First(&acct).Error)
	return &acct
}

func (s *AuthzIntegrationTestSuite) TestConversionCustomerRoles() {
	t := s.T()
	ctx, _ := s.deps.Seeder.EnsureAccount(context.Background(), t)
	ctx, org := s.deps.Seeder.EnsureOrg(ctx, t)
	other := s.deps.Seeder.CreateOrg(ctx, t)
	db := s.deps.DB.WithContext(ctx)
	type expected struct {
		accountID, assignmentID string
		key                     roles.Key
		skip                    string
	}
	var expectations []expected
	for name, tc := range map[string]struct {
		typeName app.RoleType
		version  int
		verb     string
		api      string
		document string
		mismatch bool
		human    bool
		deleted  string
		key      roles.Key
		skip     string
	}{
		"admin":              {typeName: app.RoleTypeOrgAdmin, version: 1, verb: "all", human: true, key: roles.OrgAdmin},
		"reader":             {typeName: app.RoleTypeOrgReadOnly, version: 1, verb: "read", human: true, key: roles.OrgReader},
		"modified reader":    {typeName: app.RoleTypeOrgReadOnly, version: 1, verb: "all", skip: "modified_customer_policy"},
		"modified admin":     {typeName: app.RoleTypeOrgAdmin, version: 1, verb: "read", skip: "modified_customer_policy"},
		"v2 missing API":     {typeName: app.RoleTypeOrgAdmin, version: 2, verb: "all", skip: "missing an api"},
		"restricted admin":   {typeName: app.RoleTypeOrgAdmin, version: 2, verb: "all", api: "ctl-api", key: roles.OrgAdmin},
		"runner API admin":   {typeName: app.RoleTypeOrgAdmin, version: 2, verb: "all", api: "runner", skip: "modified_customer_policy"},
		"v1 ignores API":     {typeName: app.RoleTypeOrgAdmin, version: 1, verb: "all", api: "runner", key: roles.OrgAdmin},
		"role org mismatch":  {typeName: app.RoleTypeOrgAdmin, version: 1, verb: "all", mismatch: true},
		"deleted account":    {typeName: app.RoleTypeOrgAdmin, version: 1, verb: "all", deleted: "account"},
		"deleted role":       {typeName: app.RoleTypeOrgAdmin, version: 1, verb: "all", deleted: "role"},
		"revoked assignment": {typeName: app.RoleTypeOrgAdmin, version: 1, verb: "all", deleted: "assignment"},
		"deleted policy":     {typeName: app.RoleTypeOrgAdmin, version: 1, verb: "all", deleted: "policy", skip: "expected_one_live_policy"},
		"deprecated":         {typeName: app.RoleTypeOrgSupport, version: 1, verb: "all", skip: "unsupported_role_type"},
		"hosted installer":   {typeName: app.RoleTypeHostedInstaller, version: 1, verb: "all"},
		"malformed document": {typeName: app.RoleTypeOrgAdmin, version: 3, document: `{"kind":"unexpected"}`, skip: "invalid policy kind"},
		"document admin":     {typeName: app.RoleTypeOrgAdmin, version: 3, document: `{"kind":"bundle","binding_kind":"org","permissions":["org.read","org.write"]}`, key: roles.OrgAdmin},
		"document reader":    {typeName: app.RoleTypeOrgReadOnly, version: 3, document: `{"kind":"bundle","binding_kind":"org","permissions":["org.read"]}`, key: roles.OrgReader},
	} {
		t.Run(name, func(t *testing.T) {
			var acct *app.Account
			if tc.human {
				acct = s.deps.Seeder.CreateAccount(ctx, t)
			} else {
				acct = s.deps.Seeder.CreateServiceAccount(ctx, t, domains.NewAccountID())
			}
			role := app.Role{OrgID: generics.NewNullString(org.ID), RoleType: tc.typeName, Version: tc.version, Title: "Untrusted label"}
			require.NoError(t, db.Create(&role).Error)
			policy := app.Policy{RoleID: role.ID, OrgID: role.OrgID, Permissions: pgtype.Hstore{}}
			if tc.verb != "" {
				policy.Permissions[org.ID] = generics.ToPtr(tc.verb)
			}
			if tc.api != "" {
				policy.Permissions["api"] = generics.ToPtr(tc.api)
			}
			require.NoError(t, db.Create(&policy).Error)
			bindingOrg := org.ID
			if tc.mismatch {
				bindingOrg = other.ID
			}
			binding := app.AccountRole{AccountID: acct.ID, RoleID: role.ID, OrgID: generics.NewNullString(bindingOrg)}
			require.NoError(t, db.Create(&binding).Error)
			if tc.document != "" {
				require.NoError(t, db.Table("policies").Where("id = ?", policy.ID).UpdateColumns(map[string]any{
					"permissions": nil, "document": gorm.Expr("?::jsonb", tc.document)}).Error)
			}
			switch tc.deleted {
			case "account":
				require.NoError(t, db.Delete(acct).Error)
			case "role":
				require.NoError(t, db.Delete(&role).Error)
			case "assignment":
				require.NoError(t, db.Delete(&binding).Error)
			case "policy":
				require.NoError(t, db.Delete(&policy).Error)
			}
			expectations = append(expectations, expected{acct.ID, binding.ID, tc.key, tc.skip})
		})
	}
	ids := s.standardRoleIDs(ctx, org.ID)
	var accountIDs []string
	for _, want := range expectations {
		accountIDs = append(accountIDs, want.accountID)
	}
	result, err := migration.ConvertAccounts(ctx, db, accountIDs)
	require.NoError(t, err)
	skips := map[string]string{}
	for _, skip := range result.Skips {
		skips[skip.AssignmentID] = skip.Reason
	}
	catalog, err := permissions.DefaultCatalog()
	require.NoError(t, err)
	for _, want := range expectations {
		var bindings []app.RoleBinding
		require.NoError(t, db.Where(app.RoleBinding{PrincipalID: want.accountID}).Find(&bindings).Error)
		if want.skip != "" {
			require.Contains(t, skips[want.assignmentID], want.skip)
		} else {
			require.NotContains(t, skips, want.assignmentID)
		}
		if want.key == "" {
			require.Empty(t, bindings)
			continue
		}
		require.Len(t, bindings, 1)
		require.Equal(t, ids[want.key], bindings[0].RoleID)
		require.Equal(t, permissions.KindOrg, bindings[0].ScopeKind)
		require.Equal(t, org.ID, bindings[0].ScopeID)
		grants, err := s.deps.Client.LoadBindingGrants(ctx, org.ID, want.accountID)
		require.NoError(t, err)
		target := permissions.Target{ResolvedTarget: permissions.ResolvedTarget{Scope: permissions.Scope{Kind: permissions.KindOrg, OrgID: org.ID, ID: org.ID}}}
		require.True(t, catalog.Match(permissions.Check{Operation: permissions.OrgInspect, Grants: grants, Target: target}).Matched)
		require.Equal(t, want.key == roles.OrgAdmin, catalog.Match(permissions.Check{Operation: permissions.OrgUpdate, Grants: grants, Target: target}).Matched)
		job := s.deps.Seeder.CreateRunnerJob(ctx, t, org.ID, "orgs")
		runnerTarget := permissions.Target{ResolvedTarget: permissions.ResolvedTarget{Scope: permissions.Scope{Kind: permissions.KindRunner, OrgID: org.ID, ID: job.RunnerID}}}
		require.False(t, catalog.Match(permissions.Check{Operation: permissions.RunnerHealthReport, Grants: grants, Target: runnerTarget}).Matched,
			"customer roles do not carry workload protocol access")
	}
}

func (s *AuthzIntegrationTestSuite) TestConversionWorkloads() {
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
	require.NoError(t, db.Model(&app.RunnerGroup{}).Where(app.RunnerGroup{ID: runner.RunnerGroupID}).Updates(map[string]any{"type": app.RunnerGroupTypeInstall, "owner_type": plugins.TableName(db, app.Install{}), "owner_id": install.ID}).Error)
	client := account.New(account.Params{DB: s.deps.DB, AuthzClient: s.deps.Client})
	runnerAccount, err := client.EnsureRunner(ctx, runner.ID)
	require.NoError(t, err)
	jobAccount, err := client.EnsureRunnerJob(ctx, job.ID)
	require.NoError(t, err)
	stackAccount, err := client.EnsureStack(ctx, install.InstallStack.ID)
	require.NoError(t, err)
	logAccount, err := client.IssueLogStreamToken(ctx, org.ID, *job.LogStreamID, time.Hour)
	require.NoError(t, err)
	collector, err := client.EnsureTelemetryCollector(ctx, org.ID, install.ID)
	require.NoError(t, err)
	version := s.deps.Seeder.CreateInstallStackVersion(ctx, t, install.ID, install.InstallStack.ID, install.AppConfigID)
	phoneHome, err := client.EnsurePhoneHomeServiceAccount(ctx, org.ID, install.InstallStack.ID, version.ID)
	require.NoError(t, err)
	s.deps.Seeder.CreateLegacyRole(ctx, t, org.ID, runnerAccount.ID, app.RoleTypeRunnerIdentity,
		`{"api":"runner","kind":"bundle","permissions":["org.read","org.write"],"binding_kind":"org"}`)
	s.deps.Seeder.CreateLegacyRole(ctx, t, org.ID, jobAccount.AccountID, app.RoleTypeRunnerJob,
		fmt.Sprintf(`{"api":"runner","kind":"resource_rules","binding_kind":"org","rules":[{"scope":{"kind":"runner-job","id":%q},"permissions":["runner_job.all"]},{"scope":{"kind":"install","id":%q},"permissions":["install.all"]}]}`, job.ID, install.ID))
	s.deps.Seeder.CreateLegacyRole(ctx, t, org.ID, stackAccount.AccountID, app.RoleTypeStack,
		fmt.Sprintf(`{"api":"stack","kind":"resource_rules","binding_kind":"org","rules":[{"scope":{"kind":"install","id":%q},"permissions":["stack.all"]}]}`, install.ID))
	s.deps.Seeder.CreateLegacyRole(ctx, t, org.ID, logAccount.AccountID, app.RoleTypeLogStream,
		fmt.Sprintf(`{"api":"runner","kind":"resource_rules","binding_kind":"org","rules":[{"scope":{"kind":"log_stream","id":%q},"permissions":["log_stream.create"]}]}`, *job.LogStreamID))
	s.deps.Seeder.CreateLegacyRole(ctx, t, org.ID, collector.AccountID, app.RoleTypeTelemetryCollector,
		fmt.Sprintf(`{"api":"runner","kind":"resource_rules","binding_kind":"org","rules":[{"scope":{"kind":"install","id":%q},"permissions":["telemetry.all"]}]}`, install.ID))
	s.deps.Seeder.CreateLegacyRole(ctx, t, org.ID, phoneHome.AccountID, app.RoleTypePhoneHome,
		fmt.Sprintf(`{"kind":"resource_rules","binding_kind":"org","rules":[{"scope":{"kind":"phone_home","id":%q},"permissions":["phone_home.create"]}]}`, version.ID))
	require.NoError(t, db.Unscoped().Where("principal_id IN ?", []string{runnerAccount.ID, jobAccount.AccountID, stackAccount.AccountID, logAccount.AccountID, collector.AccountID, phoneHome.AccountID}).Delete(&app.RoleBinding{}).Error)
	type want struct {
		key  roles.Key
		kind permissions.ResourceKind
		id   string
	}
	wants := map[string][]want{
		runnerAccount.ID:       {{roles.Runner, permissions.KindRunner, runner.ID}, {roles.RunnerInstall, permissions.KindInstall, install.ID}},
		jobAccount.AccountID:   {{roles.RunnerJob, permissions.KindRunnerJob, job.ID}, {roles.JobRunner, permissions.KindRunner, runner.ID}, {roles.JobInstall, permissions.KindInstall, install.ID}},
		stackAccount.AccountID: {{roles.Stack, permissions.KindInstall, install.ID}},
		logAccount.AccountID:   {{roles.LogStream, permissions.KindLogStream, *job.LogStreamID}},
		collector.AccountID:    {{roles.TelemetryCollector, permissions.KindInstall, install.ID}},
		phoneHome.AccountID:    {{roles.PhoneHome, permissions.KindPhoneHome, version.ID}},
	}
	catalog, err := permissions.DefaultCatalog()
	require.NoError(t, err)
	var accountIDs []string
	for id := range wants {
		accountIDs = append(accountIDs, id)
	}
	result, err := migration.ConvertAccounts(ctx, db, accountIDs)
	require.NoError(t, err)
	require.Empty(t, result.Skips)
	require.Zero(t, result.Stale)
	require.EqualValues(t, 9, result.Created, "every workload binding is derived from its owner")
	for accountID, expected := range wants {
		var bindings []app.RoleBinding
		require.NoError(t, db.Where(app.RoleBinding{PrincipalID: accountID}).Order("scope_kind").Find(&bindings).Error)
		var got []want
		for _, binding := range bindings {
			for key, id := range ids {
				if id == binding.RoleID {
					got = append(got, want{key, binding.ScopeKind, binding.ScopeID})
				}
			}
			require.Equal(t, app.BindingSourceBackfill, binding.Source)
		}
		require.ElementsMatch(t, expected, got, accountID)
	}
	for name, tc := range map[string]struct {
		accountID  string
		operation  permissions.OperationID
		kind       permissions.ResourceKind
		id         string
		legacyKind permissions.ResourceKind
		verb       permissions.Permission
		api        permissions.API
	}{
		"runner health":      {runnerAccount.ID, permissions.RunnerHealthReport, permissions.KindRunner, runner.ID, permissions.KindOrg, permissions.PermissionCreate, permissions.APIRunner},
		"runner queue":       {runnerAccount.ID, permissions.RunnerQueueRead, permissions.KindRunner, runner.ID, permissions.KindOrg, permissions.PermissionRead, permissions.APIRunner},
		"job report":         {jobAccount.AccountID, permissions.RunnerJobReport, permissions.KindRunnerJob, job.ID, permissions.KindRunnerJob, permissions.PermissionCreate, permissions.APIRunner},
		"job raw plan":       {jobAccount.AccountID, permissions.RunnerJobPlanRead, permissions.KindRunnerJob, job.ID, permissions.KindRunnerJob, permissions.PermissionRead, permissions.APIRunner},
		"job execution read": {jobAccount.AccountID, permissions.RunnerJobInspect, permissions.KindRunnerJob, job.ID, permissions.KindRunnerJob, permissions.PermissionRead, permissions.APIRunner},
		"stack report":       {stackAccount.AccountID, permissions.StackReport, permissions.KindInstall, install.ID, permissions.KindStack, permissions.PermissionCreate, permissions.APIStack},
		"stack config":       {stackAccount.AccountID, permissions.StackConfigRead, permissions.KindInstall, install.ID, permissions.KindStack, permissions.PermissionRead, permissions.APIStack},
		"log append":         {logAccount.AccountID, permissions.LogStreamAppend, permissions.KindLogStream, *job.LogStreamID, permissions.KindLogStream, permissions.PermissionCreate, permissions.APIRunner},
		"collector token":    {collector.AccountID, permissions.TelemetryTokenCreate, permissions.KindInstall, install.ID, permissions.KindTelemetry, permissions.PermissionCreate, permissions.APIRunner},
		"collector settings": {collector.AccountID, permissions.TelemetrySettingsRead, permissions.KindInstall, install.ID, permissions.KindTelemetry, permissions.PermissionRead, permissions.APIRunner},
		"phone home":         {phoneHome.AccountID, permissions.StackVersionReport, permissions.KindPhoneHome, version.ID, permissions.KindPhoneHome, permissions.PermissionCreate, permissions.APIStack},
	} {
		legacy := s.historicalAccount(ctx, tc.accountID)
		require.Len(t, legacy.Roles, 1)
		api, enforced, err := migration.APIFromRole(&legacy.Roles[0])
		require.NoError(t, err, name)
		object := permissions.Object(org.ID, tc.legacyKind, tc.id)
		if tc.legacyKind == permissions.KindOrg {
			object = org.ID
		}
		verb := legacy.AllPermissions[object]
		old := (!enforced || api == tc.api) && (verb == permissions.PermissionAll || verb == tc.verb)
		require.True(t, old, "%s: historical fixture must allow its own workload operation", name)
		grants, err := s.deps.Client.LoadBindingGrants(ctx, org.ID, tc.accountID)
		require.NoError(t, err, name)
		target := permissions.Target{ResolvedTarget: permissions.ResolvedTarget{Scope: permissions.Scope{Kind: tc.kind, OrgID: org.ID, ID: tc.id}, AppID: a.ID, InstallID: install.ID}}
		require.Equal(t, old, catalog.Match(permissions.Check{Operation: tc.operation, Target: target, Grants: grants}).Matched, name)
		if tc.operation == permissions.RunnerJobInspect {
			require.True(t, enforced)
			require.Equal(t, permissions.APIRunner, api)
			t.Logf("equivalent capability newly reachable on public listener: %s on %s; legacy gate permits only %s", tc.operation, tc.accountID, api)
		}
		foreign := target
		foreign.OrgID = domains.NewOrgID()
		require.False(t, catalog.Match(permissions.Check{Operation: tc.operation, Target: foreign, Grants: grants}).Matched, name)
		target.ID = domains.NewAccountID()
		if target.Kind == permissions.KindInstall {
			target.InstallID = target.ID
		}
		require.False(t, catalog.Match(permissions.Check{Operation: tc.operation, Target: target, Grants: grants}).Matched, name)
	}
	jobGrants, err := s.deps.Client.LoadBindingGrants(ctx, org.ID, jobAccount.AccountID)
	require.NoError(t, err)
	runnerTarget := permissions.Target{ResolvedTarget: permissions.ResolvedTarget{Scope: permissions.Scope{Kind: permissions.KindRunner, OrgID: org.ID, ID: runner.ID}}}
	jobTarget := permissions.Target{ResolvedTarget: permissions.ResolvedTarget{Scope: permissions.Scope{Kind: permissions.KindRunnerJob, OrgID: org.ID, ID: job.ID}}}
	require.True(t, catalog.Match(permissions.Check{Operation: permissions.RunnerInspect, Target: runnerTarget, Grants: jobGrants}).Matched)
	scopes, err := catalog.QueryScopes(permissions.RunnerInspect, permissions.KindRunner, org.ID, jobGrants)
	require.NoError(t, err)
	require.Equal(t, []permissions.BindingScope{{Kind: permissions.KindRunner, ID: runner.ID}}, scopes)
	var jobBinding app.RoleBinding
	require.NoError(t, db.Where(app.RoleBinding{PrincipalID: jobAccount.AccountID, RoleID: ids[roles.RunnerJob]}).Take(&jobBinding).Error)
	require.NoError(t, db.Delete(&jobBinding).Error)
	jobGrants, err = s.deps.Client.LoadBindingGrants(ctx, org.ID, jobAccount.AccountID)
	require.NoError(t, err)
	require.True(t, catalog.Match(permissions.Check{Operation: permissions.RunnerInspect, Target: runnerTarget, Grants: jobGrants}).Matched)
	require.False(t, catalog.Match(permissions.Check{Operation: permissions.RunnerJobInspect, Target: jobTarget, Grants: jobGrants}).Matched)
	require.NoError(t, db.Unscoped().Model(&jobBinding).UpdateColumn("deleted_at", 0).Error)
	require.NoError(t, db.Model(&app.RoleDefinition{}).Where(app.RoleDefinition{ID: ids[roles.JobRunner]}).UpdateColumn("deleted_at", time.Now().Unix()).Error)
	jobGrants, err = s.deps.Client.LoadBindingGrants(ctx, org.ID, jobAccount.AccountID)
	require.NoError(t, err)
	require.False(t, catalog.Match(permissions.Check{Operation: permissions.RunnerInspect, Target: runnerTarget, Grants: jobGrants}).Matched)
	require.True(t, catalog.Match(permissions.Check{Operation: permissions.RunnerJobInspect, Target: jobTarget, Grants: jobGrants}).Matched)
	require.NoError(t, db.Unscoped().Model(&app.RoleDefinition{}).Where(app.RoleDefinition{ID: ids[roles.JobRunner]}).UpdateColumn("deleted_at", 0).Error)
	invalid := app.RoleBinding{OrgID: org.ID, PrincipalType: app.BindingPrincipalAccount, PrincipalID: runnerAccount.ID,
		RoleID: ids[roles.Runner], ScopeKind: permissions.KindRunner, ScopeID: runner.ID, Source: app.BindingSourceCustomer}
	require.ErrorContains(t, db.Create(&invalid).Error, "workload role")
	human := s.deps.Seeder.CreateAccount(ctx, t)
	invalid.Source, invalid.PrincipalID = app.BindingSourceSystem, human.ID
	require.NoError(t, db.Create(&invalid).Error)
	grants, err := s.deps.Client.LoadBindingGrants(ctx, org.ID, human.ID)
	require.NoError(t, err)
	require.Empty(t, grants)
	// Job accounts once held a separate install role; it becomes the job's install binding.
	legacyInstall := app.Role{OrgID: generics.NewNullString(org.ID), RoleType: app.RoleTypeRunnerInstall, Version: 2,
		Policies: []app.Policy{{OrgID: generics.NewNullString(org.ID), Permissions: pgtype.Hstore{
			"api": generics.ToPtr("runner"), org.ID + ":install/" + install.ID: generics.ToPtr("all"),
		}}},
	}
	require.NoError(t, db.Create(&legacyInstall).Error)
	require.NoError(t, db.Create(&app.AccountRole{AccountID: jobAccount.AccountID, RoleID: legacyInstall.ID, OrgID: legacyInstall.OrgID}).Error)
	result, err = migration.ConvertAccounts(ctx, db, []string{jobAccount.AccountID})
	require.NoError(t, err)
	require.Empty(t, result.Skips)
	require.Zero(t, result.Created)
	require.Equal(t, 4, result.Existing, "the legacy install role maps to the job's existing install binding")

	// A deleted owner leaves nothing to convert and is counted, not reported.
	require.NoError(t, db.Unscoped().Where("principal_id IN ?", []string{runnerAccount.ID, jobAccount.AccountID}).Delete(&app.RoleBinding{}).Error)
	require.NoError(t, db.Model(&app.Runner{}).Where(app.Runner{ID: runner.ID}).UpdateColumn("deleted_at", time.Now().Unix()).Error)
	result, err = migration.ConvertAccounts(ctx, db, []string{runnerAccount.ID, jobAccount.AccountID})
	require.NoError(t, err)
	require.Empty(t, result.Skips)
	require.Zero(t, result.Created)
	require.Equal(t, 4, result.Stale, "runner, job, job-runner and legacy job-install assignments")
}

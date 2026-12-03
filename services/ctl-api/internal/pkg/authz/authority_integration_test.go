package authz_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/nuonco/nuon/services/ctl-api/internal"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	applookup "github.com/nuonco/nuon/services/ctl-api/internal/app/apps/lookup"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/apisurface"
	authmw "github.com/nuonco/nuon/services/ctl-api/internal/middlewares/auth"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/global"
	orgmw "github.com/nuonco/nuon/services/ctl-api/internal/middlewares/org"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/public"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/account"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	guard "github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/require"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/roles"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx/keys"
	"github.com/nuonco/nuon/services/ctl-api/tests"
	"github.com/nuonco/nuon/services/ctl-api/tests/testseed"
)

func (s *EnsureStackInstallRoleTestSuite) TestNativeRequestAuthority() {
	t := s.T()
	ctx, principal := s.deps.Seeder.EnsureAccount(context.Background(), t)
	ctx, org := s.deps.Seeder.EnsureOrg(ctx, t)
	ids := s.standardRoleIDs(ctx, org.ID)
	a := s.deps.Seeder.CreateApp(ctx, t)
	sibling := s.deps.Seeder.CreateApp(ctx, t)
	foreignOrg := s.deps.Seeder.CreateOrg(ctx, t)
	foreignApp := s.deps.Seeder.CreateApp(cctx.SetOrgIDContext(ctx, foreignOrg.ID), t)
	require.NoError(t, s.deps.Client.CreateOrgRoles(ctx, org.ID))
	require.NoError(t, s.deps.Client.AddAccountOrgRole(ctx, app.RoleTypeOrgAdmin, org.ID, principal.ID))
	require.NoError(t, s.deps.DB.WithContext(ctx).Preload("Roles.Org").Preload("Roles.Policies").First(principal).Error)
	legacy, err := s.deps.Client.LoadAccountPermissions(ctx, principal)
	require.NoError(t, err)
	require.NoError(t, legacy.CanPerform(org.ID, permissions.PermissionAll, false))
	principal.Authority = legacy
	identity := authz.Identity{AccountID: principal.ID, CredentialID: "authenticated_token", OrgID: org.ID}
	empty, err := s.deps.Client.LoadAuthority(ctx, identity)
	require.NoError(t, err)
	point := permissions.Target{ResolvedTarget: permissions.ResolvedTarget{
		Scope: permissions.Scope{Kind: permissions.KindApp, OrgID: org.ID, ID: a.ID}, AppID: a.ID,
	}}
	require.False(t, empty.Check(permissions.AppInspect, point).Matched)
	binding := app.RoleBinding{OrgID: org.ID, PrincipalType: app.BindingPrincipalAccount, PrincipalID: principal.ID,
		RoleID: ids[roles.AppReader], ScopeKind: permissions.KindApp, ScopeID: a.ID, Source: app.BindingSourceCustomer}
	require.NoError(t, s.deps.DB.WithContext(ctx).Create(&binding).Error)
	authority, err := s.deps.Client.LoadAuthority(ctx, identity)
	require.NoError(t, err)
	require.True(t, authority.Check(permissions.AppInspect, point).Matched)
	resolve := func(c *gin.Context) (permissions.Target, error) {
		resolved, err := applookup.ByRef(c.Request.Context(), s.deps.DB, org.ID, c.Param("app_id"))
		if err != nil {
			return permissions.Target{}, err
		}
		return permissions.Target{ResolvedTarget: permissions.ResolvedTarget{
			Scope: permissions.Scope{Kind: permissions.KindApp, OrgID: resolved.OrgID, ID: resolved.ID}, AppID: resolved.ID,
		}}, nil
	}
	for name, tc := range map[string]struct {
		authority *authz.Authority
		appID     string
		rules     []guard.Rule
		status    int
	}{
		"selected app":       {authority, a.ID, []guard.Rule{guard.Point(permissions.AppInspect, resolve)}, http.StatusOK},
		"canonical app name": {authority, a.Name, []guard.Rule{guard.Point(permissions.AppInspect, resolve)}, http.StatusOK},
		"all selected": {authority, a.ID, []guard.Rule{guard.All(func(*gin.Context) ([]authz.Requirement, error) {
			return []authz.Requirement{{Operation: permissions.AppInspect, Target: point}}, nil
		})}, http.StatusOK},
		"sibling app":            {authority, sibling.ID, []guard.Rule{guard.Point(permissions.AppInspect, resolve)}, http.StatusNotFound},
		"foreign app":            {authority, foreignApp.ID, []guard.Rule{guard.Point(permissions.AppInspect, resolve)}, http.StatusNotFound},
		"unresolved app":         {authority, "missing", []guard.Rule{guard.Point(permissions.AppInspect, resolve)}, http.StatusNotFound},
		"wrong operation":        {authority, a.ID, []guard.Rule{guard.Point(permissions.AppDelete, resolve)}, http.StatusNotFound},
		"org not implied":        {authority, a.ID, []guard.Rule{guard.Organization(permissions.OrgUpdate)}, http.StatusForbidden},
		"any org not implied":    {authority, a.ID, []guard.Rule{guard.AnyOrganization(permissions.AppInspect, permissions.OrgUpdate)}, http.StatusForbidden},
		"empty org alternatives": {authority, a.ID, []guard.Rule{guard.AnyOrganization()}, http.StatusForbidden},
		"no native grants":       {empty, a.ID, []guard.Rule{guard.Point(permissions.AppInspect, resolve)}, http.StatusNotFound},
		"missing native":         {nil, a.ID, []guard.Rule{guard.Point(permissions.AppInspect, resolve)}, http.StatusForbidden},
		"missing rules":          {authority, a.ID, nil, http.StatusInternalServerError},
		"missing resolver":       {authority, a.ID, []guard.Rule{{}}, http.StatusInternalServerError},
		"nil point resolver":     {authority, a.ID, []guard.Rule{guard.Point(permissions.AppInspect, nil)}, http.StatusInternalServerError},
		"empty all": {authority, a.ID, []guard.Rule{guard.All(func(*gin.Context) ([]authz.Requirement, error) {
			return nil, nil
		})}, http.StatusNotFound},
		"all must pass": {authority, a.ID, []guard.Rule{guard.All(func(*gin.Context) ([]authz.Requirement, error) {
			other := point
			other.ID, other.AppID = sibling.ID, sibling.ID
			return []authz.Requirement{{Operation: permissions.AppInspect, Target: point}, {Operation: permissions.AppInspect, Target: other}}, nil
		})}, http.StatusNotFound},
	} {
		s.Run(name, func() {
			t := s.T()
			router := tests.NewTestRouter(tests.RouterOptions{L: zap.NewNop(), DB: s.deps.DB, TestOrg: org})
			router.Use(func(c *gin.Context) {
				requestCtx := cctx.SetAccountContext(c.Request.Context(), principal)
				requestCtx = cctx.SetOrgContext(requestCtx, org)
				requestCtx = context.WithValue(requestCtx, keys.TokenIDCtxKey, identity.CredentialID)
				if tc.authority != nil {
					requestCtx = authz.WithAuthority(requestCtx, tc.authority)
				}
				c.Request = c.Request.WithContext(requestCtx)
				cctx.SetAccountGinContext(c, principal)
				cctx.SetTokenIDGinContext(c, identity.CredentialID)
			})
			called := false
			guard.NativeRoute(router, tc.rules...).GET("/v1/apps/:app_id", func(c *gin.Context) {
				called = true
				access, err := guard.Access(c)
				require.NoError(t, err)
				checked, err := access.Target(permissions.AppInspect)
				require.NoError(t, err)
				c.JSON(http.StatusOK, gin.H{"id": checked.ID})
			})
			rr := httptest.NewRecorder()
			router.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/v1/apps/"+tc.appID, nil))
			require.Equal(t, tc.status, rr.Code, rr.Body.String())
			require.Equal(t, tc.status == http.StatusOK, called)
			if called {
				require.JSONEq(t, `{"id":"`+a.ID+`"}`, rr.Body.String())
			}
		})
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	failed, err := s.deps.Client.LoadAuthority(canceled, identity)
	require.Error(t, err)
	require.Nil(t, failed)
	require.NoError(t, s.deps.DB.WithContext(ctx).Delete(&binding).Error)
	revoked, err := s.deps.Client.LoadAuthority(ctx, identity)
	require.NoError(t, err)
	require.False(t, revoked.Check(permissions.AppInspect, point).Matched)
	require.NoError(t, legacy.CanPerform(org.ID, permissions.PermissionAll, false))
	var retained int64
	require.NoError(t, s.deps.DB.Model(&app.AccountRole{}).Where(app.AccountRole{AccountID: principal.ID}).Count(&retained).Error)
	require.EqualValues(t, 1, retained)
	orgBinding := app.RoleBinding{OrgID: org.ID, PrincipalType: app.BindingPrincipalAccount, PrincipalID: principal.ID,
		RoleID: ids[roles.OrgReader], ScopeKind: permissions.KindOrg, ScopeID: org.ID, Source: app.BindingSourceCustomer}
	require.NoError(t, s.deps.DB.WithContext(ctx).Create(&orgBinding).Error)
	orgAuthority, err := s.deps.Client.LoadAuthority(ctx, identity)
	require.NoError(t, err)
	router := tests.NewTestRouter(tests.RouterOptions{L: zap.NewNop(), DB: s.deps.DB, TestOrg: org})
	router.Use(func(c *gin.Context) {
		requestCtx := cctx.SetAccountContext(c.Request.Context(), principal)
		requestCtx = cctx.SetOrgContext(requestCtx, org)
		requestCtx = context.WithValue(requestCtx, keys.TokenIDCtxKey, identity.CredentialID)
		c.Request = c.Request.WithContext(authz.WithAuthority(requestCtx, orgAuthority))
	})
	parent := guard.NativeRoute(router, guard.Organization(permissions.OrgInspect))
	guard.NativeRoute(parent, guard.Point(permissions.AppInspect, resolve)).GET("/v1/apps/:app_id", func(c *gin.Context) {
		access, err := guard.Access(c)
		require.NoError(t, err)
		require.Len(t, access.Requirements(), 2)
		checkedOrg, err := access.Target(permissions.OrgInspect)
		require.NoError(t, err)
		require.Equal(t, org.ID, checkedOrg.ID)
		checkedApp, err := access.Target(permissions.AppInspect)
		require.NoError(t, err)
		c.JSON(http.StatusOK, gin.H{"id": checkedApp.ID})
	})
	rr := httptest.NewRecorder()
	router.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/v1/apps/"+a.ID, nil))
	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
	require.JSONEq(t, `{"id":"`+a.ID+`"}`, rr.Body.String())
}

func (s *EnsureStackInstallRoleTestSuite) TestNativeCollectionConsumption() {
	t := s.T()
	ctx, _ := s.deps.Seeder.EnsureAccount(context.Background(), t)
	ctx, org := s.deps.Seeder.EnsureOrg(ctx, t)
	definitions := s.standardRoleIDs(ctx, org.ID)
	ids := []string{s.deps.Seeder.CreateApp(ctx, t).ID, s.deps.Seeder.CreateApp(ctx, t).ID, s.deps.Seeder.CreateApp(ctx, t).ID}
	sort.Strings(ids)
	foreign := s.deps.Seeder.CreateOrg(ctx, t)
	s.deps.Seeder.CreateApp(cctx.SetOrgContext(ctx, foreign), t)
	for name, tc := range map[string]struct {
		scope   string
		consume string
		offset  int
		count   int64
		status  int
	}{
		"exact scope before pagination": {ids[2], "query", 0, 1, 200},
		"offset after filtering":        {ids[2], "query", 1, 1, 200},
		"wildcard stays in org":         {"*", "query", 0, 3, 200},
		"no grants yields empty list":   {"", "query", 0, 0, 200},
		"raw consumer rejected":         {ids[2], "raw", 0, 0, 500},
		"raw subquery stays filterable": {ids[2], "subquery", 0, 1, 200},
		"omitted filter":                {ids[2], "omit", 0, 0, 500},
		"unused scope":                  {ids[2], "unused", 0, 0, 500},
		"dry run is not consumption":    {ids[2], "dryrun", 0, 0, 500},
		"stream cannot bypass":          {ids[2], "flush", 0, 0, 500},
		"no body cannot bypass":         {ids[2], "empty", 0, 0, 500},
		"handler error retains status":  {ids[2], "error", 0, 0, 404},
	} {
		s.Run(name, func() {
			t := s.T()
			_, acct := s.deps.Seeder.EnsureAccount(ctx, t)
			if tc.scope != "" {
				binding := app.RoleBinding{OrgID: org.ID, PrincipalType: app.BindingPrincipalAccount, PrincipalID: acct.ID,
					RoleID: definitions[roles.AppReader], ScopeKind: permissions.KindApp, ScopeID: tc.scope, Source: app.BindingSourceCustomer}
				require.NoError(t, s.deps.DB.WithContext(ctx).Create(&binding).Error)
			}
			authority, err := s.deps.Client.LoadAuthority(ctx, authz.Identity{AccountID: acct.ID, CredentialID: "test_token", OrgID: org.ID})
			require.NoError(t, err)
			router := tests.NewTestRouter(tests.RouterOptions{L: zap.NewNop(), DB: s.deps.DB, TestOrg: org})
			router.Use(func(c *gin.Context) {
				cctx.SetAccountGinContext(c, acct)
				cctx.SetTokenIDGinContext(c, "test_token")
				c.Request = c.Request.WithContext(authz.WithAuthority(c.Request.Context(), authority))
			})
			resources := func(c *gin.Context) (*authz.Resources, error) {
				return authz.NewResources(s.deps.DB.WithContext(c.Request.Context()).Model(&app.App{}).
					Select("id, org_id, id AS app_id, NULL AS install_id, NULL AS runner_job_id, NULL AS runner_id"), permissions.KindApp, org.ID)
			}
			guard.NativeRoute(router, guard.Collection(permissions.AppInspect, resources)).GET("/apps", func(c *gin.Context) {
				filter := guard.CollectionScope(c, clause.Column{Name: "id"})
				query := s.deps.DB.WithContext(c.Request.Context()).Model(&app.App{})
				if tc.consume == "subquery" {
					query = s.deps.DB.WithContext(c.Request.Context()).Table("(?) AS candidates",
						s.deps.DB.Raw("SELECT id FROM apps WHERE org_id = ?", org.ID))
				}
				switch tc.consume {
				case "query", "subquery":
					var count int64
					require.NoError(t, query.Scopes(filter).Count(&count).Error)
					require.Equal(t, tc.count, count)
					var page []string
					require.NoError(t, query.Scopes(filter).Order("id").Offset(tc.offset).Limit(1).Pluck("id", &page).Error)
					if tc.count == 0 || tc.offset == 1 {
						require.Empty(t, page)
					} else if tc.scope == "*" {
						require.Equal(t, []string{ids[0]}, page)
					} else {
						require.Equal(t, []string{ids[2]}, page)
					}
					c.JSON(200, gin.H{"ids": page, "count": count})
					return
				case "raw":
					var rows []string
					result := query.Raw("SELECT id FROM apps WHERE org_id = ?", org.ID).Scopes(filter).Scan(&rows)
					require.Error(t, result.Error)
					require.Empty(t, rows)
					access, err := guard.Access(c)
					require.NoError(t, err)
					selection, err := access.Collection()
					require.NoError(t, err)
					require.False(t, selection.Applied())
				case "unused":
					_ = query.Scopes(filter)
				case "dryrun":
					var rows []app.App
					require.NoError(t, query.Session(&gorm.Session{DryRun: true}).Scopes(filter).Find(&rows).Error)
				case "flush":
					c.Writer.Flush()
				case "empty":
					return
				case "error":
					c.Error(stderr.ErrNotFound{Err: gorm.ErrRecordNotFound})
					return
				}
				c.JSON(200, gin.H{"secret": "unfiltered"})
			})
			rr := httptest.NewRecorder()
			router.ServeHTTP(rr, httptest.NewRequest("GET", "/apps", nil))
			require.Equal(t, tc.status, rr.Code, rr.Body.String())
			require.NotContains(t, rr.Body.String(), "unfiltered")
		})
	}
}

func (s *EnsureStackInstallRoleTestSuite) TestNativeWorkflowCollection() {
	t := s.T()
	ctx, principal := s.deps.Seeder.EnsureAccount(context.Background(), t)
	ctx, org := s.deps.Seeder.EnsureOrg(ctx, t)
	definitions := s.standardRoleIDs(ctx, org.ID)
	a := s.deps.Seeder.CreateApp(ctx, t)
	sibling := s.deps.Seeder.CreateApp(ctx, t)
	want := s.deps.Seeder.CreateWorkflow(ctx, t, a.ID, app.WorkflowTypeAppConfigBuild, testseed.WithWorkflowOwnerType("apps"))
	s.deps.Seeder.CreateWorkflow(ctx, t, sibling.ID, app.WorkflowTypeAppConfigBuild, testseed.WithWorkflowOwnerType("apps"))
	foreign := s.deps.Seeder.CreateOrg(ctx, t)
	foreignCtx := cctx.SetOrgContext(ctx, foreign)
	foreignApp := s.deps.Seeder.CreateApp(foreignCtx, t)
	s.deps.Seeder.CreateWorkflow(foreignCtx, t, foreignApp.ID, app.WorkflowTypeAppConfigBuild, testseed.WithWorkflowOwnerType("apps"))
	binding := app.RoleBinding{OrgID: org.ID, PrincipalType: app.BindingPrincipalAccount, PrincipalID: principal.ID,
		RoleID: definitions[roles.AppReader], ScopeKind: permissions.KindApp, ScopeID: a.ID, Source: app.BindingSourceCustomer}
	require.NoError(t, s.deps.DB.WithContext(ctx).Create(&binding).Error)
	authority, err := s.deps.Client.LoadAuthority(ctx, authz.Identity{AccountID: principal.ID, CredentialID: "test_token", OrgID: org.ID})
	require.NoError(t, err)
	query := s.deps.DB.WithContext(ctx).Model(&app.Workflow{}).Where(app.Workflow{OwnerType: "apps"}).
		Select("id, org_id, owner_id AS app_id, NULL AS install_id, NULL AS runner_job_id, NULL AS runner_id")
	for name, tc := range map[string]struct {
		kind permissions.ResourceKind
		org  string
		ok   bool
	}{
		"workflow":     {permissions.KindWorkflow, org.ID, true},
		"unknown kind": {"unknown", org.ID, false},
		"missing org":  {permissions.KindWorkflow, "", false},
		"wildcard org": {permissions.KindWorkflow, "*", false},
	} {
		s.Run(name, func() {
			t := s.T()
			resources, err := authz.NewResources(query, tc.kind, tc.org)
			if !tc.ok {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			selection, err := authority.Select(permissions.WorkflowInspect, resources)
			require.NoError(t, err)
			var ids []string
			require.NoError(t, s.deps.DB.WithContext(ctx).Model(&app.Workflow{}).
				Scopes(selection.Scope(clause.Column{Name: "id"})).Pluck("id", &ids).Error)
			require.Equal(t, []string{want.ID}, ids)
			require.True(t, selection.Applied())
		})
	}
}

func (s *EnsureStackInstallRoleTestSuite) TestNativeBearerAdmission() {
	t := s.T()
	ctx, principal := s.deps.Seeder.EnsureAccount(context.Background(), t)
	ctx, org := s.deps.Seeder.EnsureOrg(ctx, t)
	a := s.deps.Seeder.CreateApp(ctx, t)
	sibling := s.deps.Seeder.CreateApp(ctx, t)
	foreign := s.deps.Seeder.CreateOrg(ctx, t)
	definitions := s.standardRoleIDs(ctx, org.ID)
	require.NoError(t, s.deps.Client.CreateOrgRoles(ctx, org.ID))
	require.NoError(t, s.deps.Client.AddAccountOrgRole(ctx, app.RoleTypeOrgAdmin, org.ID, principal.ID))
	binding := app.RoleBinding{OrgID: org.ID, PrincipalType: app.BindingPrincipalAccount, PrincipalID: principal.ID,
		RoleID: definitions[roles.AppReader], ScopeKind: permissions.KindApp, ScopeID: a.ID, Source: app.BindingSourceCustomer}
	require.NoError(t, s.deps.DB.WithContext(ctx).Create(&binding).Error)
	secondOrg := s.deps.Seeder.CreateOrg(ctx, t)
	secondApp := s.deps.Seeder.CreateApp(cctx.SetOrgContext(ctx, secondOrg), t)
	secondDefinitions := s.standardRoleIDs(ctx, secondOrg.ID)
	secondBinding := app.RoleBinding{OrgID: secondOrg.ID, PrincipalType: app.BindingPrincipalAccount, PrincipalID: principal.ID,
		RoleID: secondDefinitions[roles.AppReader], ScopeKind: permissions.KindApp, ScopeID: secondApp.ID, Source: app.BindingSourceCustomer}
	require.NoError(t, s.deps.DB.WithContext(ctx).Create(&secondBinding).Error)
	token := s.deps.Seeder.CreateToken(ctx, t, principal, time.Now().Add(time.Hour))
	require.NoError(t, s.deps.DB.Model(token).Updates(map[string]any{"token_type": app.TokenTypeOAuth, "role": string(app.RoleTypeOrgAdmin)}).Error)
	client := account.New(account.Params{DB: s.deps.DB, AuthzClient: s.deps.Client})
	job := s.deps.Seeder.CreateRunnerJob(ctx, t, a.ID, "apps")
	otherJob := s.deps.Seeder.CreateRunnerJob(ctx, t, a.ID, "apps")
	var runner app.Runner
	require.NoError(t, s.deps.DB.Where(app.Runner{ID: job.RunnerID}).Take(&runner).Error)
	require.NoError(t, s.deps.DB.Model(&app.RunnerGroup{}).Where(app.RunnerGroup{ID: runner.RunnerGroupID}).Update("owner_type", "orgs").Error)
	runnerAccount, err := client.EnsureRunner(ctx, job.RunnerID)
	require.NoError(t, err)
	runnerToken := s.deps.Seeder.CreateToken(ctx, t, runnerAccount, time.Now().Add(time.Hour))
	runnerAuthority, err := s.deps.Client.LoadAuthority(ctx, authz.Identity{AccountID: runnerAccount.ID, CredentialID: runnerToken.ID, OrgID: org.ID})
	require.NoError(t, err)
	jobAccount, err := client.EnsureRunnerJob(ctx, job.ID)
	require.NoError(t, err)
	jobAuthority, err := s.deps.Client.LoadAuthority(ctx, authz.Identity{AccountID: jobAccount.AccountID, CredentialID: "job_token", OrgID: org.ID})
	require.NoError(t, err)
	for name, tc := range map[string]struct {
		authority *authz.Authority
		kind      permissions.ResourceKind
		op        permissions.OperationID
		column    string
		want      []string
	}{
		"associated logs":             {runnerAuthority, permissions.KindLogStream, permissions.LogStreamAppend, "log_stream_id", []string{*job.LogStreamID}},
		"assigned jobs":               {runnerAuthority, permissions.KindRunnerJob, permissions.RunnerJobClaim, "id", []string{job.ID}},
		"claim is not report":         {runnerAuthority, permissions.KindRunnerJob, permissions.RunnerJobReport, "id", nil},
		"job reads assigned runner":   {jobAuthority, permissions.KindRunner, permissions.RunnerInspect, "runner_id", []string{job.RunnerID}},
		"job reads runner templates":  {jobAuthority, permissions.KindRunner, permissions.RunnerSandboxConfigRead, "runner_id", []string{job.RunnerID}},
		"job cannot control a runner": {jobAuthority, permissions.KindRunner, permissions.RunnerControl, "runner_id", nil},
	} {
		s.Run(name, func() {
			t := s.T()
			resources, err := authz.NewResources(s.deps.DB.WithContext(ctx).Model(&app.RunnerJob{}).
				Select(tc.column+" AS id, org_id, NULL AS app_id, NULL AS install_id, id AS runner_job_id, runner_id"), tc.kind, org.ID)
			require.NoError(t, err)
			selection, err := tc.authority.Select(tc.op, resources)
			require.NoError(t, err)
			var ids []string
			require.NoError(t, s.deps.DB.WithContext(ctx).Model(&app.RunnerJob{}).Scopes(selection.Scope(clause.Column{Name: tc.column})).Pluck(tc.column, &ids).Error)
			require.ElementsMatch(t, tc.want, ids)
			for _, candidate := range []*app.RunnerJob{job, otherJob} {
				id := candidate.ID
				if tc.kind == permissions.KindLogStream {
					id = *candidate.LogStreamID
				}
				target := permissions.Target{ResolvedTarget: permissions.ResolvedTarget{Scope: permissions.Scope{Kind: tc.kind, OrgID: org.ID, ID: id}},
					RelatedRunners: []permissions.Scope{{Kind: permissions.KindRunner, OrgID: org.ID, ID: candidate.RunnerID}}}
				if tc.kind == permissions.KindRunner {
					id, target.ID = candidate.RunnerID, candidate.RunnerID
					target.RelatedRunners = nil
				}
				require.Equal(t, slices.Contains(tc.want, id), tc.authority.Check(tc.op, target).Matched)
			}
		})
	}
	for _, surface := range []permissions.API{permissions.APICtl, permissions.APIRunner, permissions.APIStack} {
		s.Run(string(surface), func() {
			t := s.T()
			selectOrg := orgmw.New(orgmw.Params{DB: s.deps.DB, AuthzClient: s.deps.Client}).Handler()
			if surface != permissions.APICtl {
				selectOrg = orgmw.NewRunner(orgmw.Params{DB: s.deps.DB, AuthzClient: s.deps.Client}).Handler()
			}
			implicitOrgStatus := 403
			if surface != permissions.APICtl {
				implicitOrgStatus = 204
			}
			router := tests.NewTestRouter(tests.RouterOptions{L: zap.NewNop(), DB: s.deps.DB, AdditionalMiddlewares: []gin.HandlerFunc{
				public.New(public.Params{L: zap.NewNop(), Cfg: &internal.Config{}}).Handler(), global.New(zap.NewNop()).Handler(),
				authmw.New(authmw.Params{L: zap.NewNop(), DB: s.deps.DB, AcctClient: client}).Handler(),
				selectOrg, apisurface.New(apisurface.Params{}).Handler(surface),
			}})
			resolve := func(c *gin.Context) (permissions.Target, error) {
				orgID, err := cctx.OrgIDFromContext(c.Request.Context())
				if err != nil {
					return permissions.Target{}, err
				}
				selected, err := applookup.ByRef(c.Request.Context(), s.deps.DB, orgID, c.Param("app_id"))
				if err != nil {
					return permissions.Target{}, err
				}
				return permissions.Target{ResolvedTarget: permissions.ResolvedTarget{Scope: permissions.Scope{Kind: permissions.KindApp, OrgID: selected.OrgID, ID: selected.ID}, AppID: selected.ID}}, nil
			}
			guard.NativeRoute(router, guard.Point(permissions.AppInspect, resolve)).GET("/apps/:app_id", func(c *gin.Context) { c.JSON(200, gin.H{"allowed": true}) })
			guard.NativeRoute(router, guard.Point(permissions.RunnerHealthReport, func(c *gin.Context) (permissions.Target, error) {
				var runner app.Runner
				err := s.deps.DB.WithContext(c.Request.Context()).Where(app.Runner{ID: c.Param("runner_id"), OrgID: org.ID}).Take(&runner).Error
				return permissions.Target{ResolvedTarget: permissions.ResolvedTarget{Scope: permissions.Scope{Kind: permissions.KindRunner, OrgID: runner.OrgID, ID: runner.ID}}}, err
			})).POST("/runners/:runner_id/health", func(c *gin.Context) { c.Status(204) })
			router.GET("/undeclared", func(c *gin.Context) { t.Error("undeclared handler ran") })
			guard.IdentityRoute(router).GET("/v1/account", func(c *gin.Context) { c.JSON(200, gin.H{"id": principal.ID}) })
			router.GET("/v1/general/current-user", func(c *gin.Context) { t.Error("undeclared global handler ran") })
			router.GET("/livez", func(c *gin.Context) { c.Status(200) })
			for name, tc := range map[string]struct {
				path, bearer, org string
				status            int
			}{
				"scoped principal":             {"/apps/" + a.ID, token.Token, org.ID, 200},
				"second org scoped access":     {"/apps/" + secondApp.ID, token.Token, secondOrg.ID, 200},
				"scope cannot cross org":       {"/apps/" + a.ID, token.Token, secondOrg.ID, 404},
				"multi-org requires selection": {"/apps/" + a.ID, token.Token, "", 403},
				"sibling denied":               {"/apps/" + sibling.ID, token.Token, org.ID, 404},
				"foreign org denied":           {"/apps/" + a.ID, token.Token, foreign.ID, 403},
				"missing declaration":          {"/undeclared", token.Token, org.ID, 500},
				"global identity":              {"/v1/account", token.Token, "", 200},
				"global requires declaration":  {"/v1/general/current-user", token.Token, "", 500},
				"invalid bearer":               {"/v1/account", "invalid", "", 401},
				"public unauthenticated":       {"/livez", "", "", 200},
				"workload on every listener":   {"/runners/" + job.RunnerID + "/health", runnerToken.Token, org.ID, 204},
				"workload default org":         {"/runners/" + job.RunnerID + "/health", runnerToken.Token, "", implicitOrgStatus},
				"workload sibling denied":      {"/runners/" + otherJob.RunnerID + "/health", runnerToken.Token, org.ID, 404},
				"workload lacks app access":    {"/apps/" + a.ID, runnerToken.Token, org.ID, 404},
				"customer lacks protocol":      {"/runners/" + job.RunnerID + "/health", token.Token, org.ID, 404},
			} {
				s.Run(name, func() {
					method := "GET"
					if strings.HasPrefix(tc.path, "/runners/") {
						method = "POST"
					}
					r := httptest.NewRequest(method, tc.path, nil)
					r.Header.Set("Authorization", "Bearer "+tc.bearer)
					r.Header.Set("X-Nuon-Org-ID", tc.org)
					rr := httptest.NewRecorder()
					router.ServeHTTP(rr, r)
					require.Equal(s.T(), tc.status, rr.Code, rr.Body.String())
				})
			}
			tx := s.deps.DB.Begin()
			require.NoError(t, tx.Error)
			defer tx.Rollback()
			require.NoError(t, tx.Delete(&binding).Error)
			revokedClient := account.New(account.Params{DB: tx, AuthzClient: authz.New(authz.Params{DB: tx})})
			revokedRouter := tests.NewTestRouter(tests.RouterOptions{L: zap.NewNop(), DB: tx, AdditionalMiddlewares: []gin.HandlerFunc{
				global.New(zap.NewNop()).Handler(),
				authmw.New(authmw.Params{L: zap.NewNop(), DB: tx, AcctClient: revokedClient}).Handler(),
				orgmw.New(orgmw.Params{DB: tx, AuthzClient: authz.New(authz.Params{DB: tx})}).Handler(),
				apisurface.New(apisurface.Params{}).Handler(surface),
			}})
			guard.NativeRoute(revokedRouter, guard.Point(permissions.AppInspect, resolve)).GET("/apps/:app_id", func(c *gin.Context) { t.Error("revoked handler ran") })
			r := httptest.NewRequest("GET", "/apps/"+a.ID, nil)
			r.Header.Set("Authorization", "Bearer "+token.Token)
			r.Header.Set("X-Nuon-Org-ID", org.ID)
			rr := httptest.NewRecorder()
			revokedRouter.ServeHTTP(rr, r)
			require.Equal(t, 403, rr.Code, rr.Body.String())
			require.NoError(t, tx.Exec("ALTER TABLE role_bindings RENAME TO c5_unavailable_role_bindings").Error)
			rr = httptest.NewRecorder()
			revokedRouter.ServeHTTP(rr, r)
			require.Equal(t, 500, rr.Code, rr.Body.String())
		})
	}
	require.NoError(t, s.deps.DB.Delete(&binding).Error)
	require.NoError(t, s.deps.DB.Delete(&secondBinding).Error)
	loaded, err := client.FetchNativeAccount(ctx, principal.ID)
	require.NoError(t, err)
	require.Empty(t, loaded.OrgIDs, "legacy admin must not restore native membership")
	require.Nil(t, loaded.Authority)
}

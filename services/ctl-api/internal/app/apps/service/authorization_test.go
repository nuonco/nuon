package service

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/pkg/shortid/domains"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/apisurface"
	authmw "github.com/nuonco/nuon/services/ctl-api/internal/middlewares/auth"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/global"
	orgmw "github.com/nuonco/nuon/services/ctl-api/internal/middlewares/org"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/account"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
	"github.com/nuonco/nuon/services/ctl-api/tests"
)

func (s *AppConfigsTestSuite) TestNativeAppAdmissionAndFanout() {
	t := s.T()
	ctx := cctx.SetOrgIDContext(cctx.SetAccountContext(context.Background(), s.testAcc), s.testOrg.ID)
	current := s.service.Seeder.CreateAppConfig(ctx, t, s.testApp.ID)
	first := s.service.Seeder.CreateInstall(ctx, t, s.testApp)
	second := s.service.Seeder.CreateInstall(ctx, t, s.testApp)
	next := s.service.Seeder.CreateBareAppConfig(ctx, t, s.testApp.ID)
	sibling := s.service.Seeder.CreateApp(ctx, t)
	foreignCtx, _ := s.service.Seeder.EnsureOrg(ctx, t)
	foreign := s.service.Seeder.CreateApp(foreignCtx, t)
	_, principal := s.service.Seeder.EnsureAccount(ctx, t)
	token := s.service.Seeder.CreateToken(ctx, t, principal, time.Now().Add(time.Hour))
	bind := func(kind permissions.ResourceKind, id string, refs ...permissions.PermissionRef) {
		role := app.RoleDefinition{OrgID: s.testOrg.ID, Title: "Acme scoped operator", Permissions: refs, Scopes: []permissions.ResourceKind{kind}}
		require.NoError(t, s.service.DB.WithContext(ctx).Create(&role).Error)
		require.NoError(t, s.service.DB.WithContext(ctx).Create(&app.RoleBinding{OrgID: s.testOrg.ID, PrincipalType: app.BindingPrincipalAccount,
			PrincipalID: principal.ID, RoleID: role.ID, ScopeKind: kind, ScopeID: id, Source: app.BindingSourceCustomer}).Error)
	}
	grant := func(kind permissions.ResourceKind, id string, ops ...permissions.OperationID) {
		refs := make([]permissions.PermissionRef, len(ops))
		for i, op := range ops {
			refs[i] = op.Ref()
		}
		bind(kind, id, refs...)
	}
	grant(permissions.KindApp, s.testApp.ID, permissions.AppInspect, permissions.AppConfigWrite, permissions.AppConfigApply, permissions.AppBranchDelete)
	grant(permissions.KindInstall, first.ID, permissions.InstallConfigure)
	svc := s.service.AppsService
	router := tests.NewTestRouter(tests.RouterOptions{L: svc.l, DB: svc.db, AdditionalMiddlewares: []gin.HandlerFunc{
		global.New(svc.l).Handler(),
		authmw.New(authmw.Params{L: svc.l, DB: svc.db, MW: svc.mw, AcctClient: account.New(account.Params{DB: svc.db})}).Handler(),
		orgmw.New(orgmw.Params{L: svc.l, DB: svc.db, AuthzClient: authz.New(authz.Params{DB: svc.db})}).Handler(),
		apisurface.New(apisurface.Params{}).Handler(permissions.APICtl),
	}})
	require.NoError(t, svc.RegisterPublicRoutes(router))
	request := func(method, path string, body any) *httptest.ResponseRecorder {
		data, err := json.Marshal(body)
		require.NoError(t, err)
		r := httptest.NewRequest(method, path, bytes.NewReader(data))
		r.Header.Set("Authorization", "Bearer "+token.Token)
		r.Header.Set("X-Nuon-Org-ID", s.testOrg.ID)
		r.Header.Set("Content-Type", "application/json")
		rr := httptest.NewRecorder()
		router.ServeHTTP(rr, r)
		return rr
	}
	missing := request(http.MethodGet, "/v1/apps/"+domains.NewAppID(), nil)
	require.Equal(t, http.StatusNotFound, missing.Code, missing.Body.String())
	require.NotContains(t, missing.Body.String(), "authorization")
	for name, tc := range map[string]struct {
		path   string
		status int
	}{
		"canonical": {"/v1/apps/" + s.testApp.ID, 200},
		"alias":     {"/v1/apps/" + s.testApp.Name, 200},
		"sibling":   {"/v1/apps/" + sibling.ID, 404},
		"foreign":   {"/v1/apps/" + foreign.ID, 404},
	} {
		s.Run(name, func() {
			rr := request(http.MethodGet, tc.path, nil)
			require.Equal(s.T(), tc.status, rr.Code, rr.Body.String())
			if tc.status == http.StatusNotFound {
				require.JSONEq(s.T(), missing.Body.String(), rr.Body.String())
			}
		})
	}
	rr := request(http.MethodGet, "/v1/apps?limit=1", nil)
	require.Equal(t, 200, rr.Code, rr.Body.String())
	var listed []app.App
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &listed))
	require.Len(t, listed, 1)
	require.Equal(t, s.testApp.ID, listed[0].ID)
	rr = request(http.MethodGet, "/v1/apps?limit=1&offset=1", nil)
	require.Equal(t, 200, rr.Code, rr.Body.String())
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &listed))
	require.Empty(t, listed)
	sandboxRequest := map[string]any{
		"app_config_id": next.ID, "variables": map[string]string{}, "env_vars": map[string]string{},
		"terraform_version":           "1.7.5",
		"connected_github_vcs_config": map[string]string{"repo": "acme/example", "directory": ".", "branch": "main"},
	}
	var sandboxBefore, sandboxAfter int64
	require.NoError(t, svc.db.Model(&app.AppSandboxConfig{}).Where(app.AppSandboxConfig{AppID: s.testApp.ID}).Count(&sandboxBefore).Error)
	for _, suffix := range []string{"sandbox-config", "sandbox-configs"} {
		rr = request(http.MethodPost, fmt.Sprintf("/v1/apps/%s/%s", s.testApp.ID, suffix), sandboxRequest)
		require.Equal(t, 404, rr.Code, rr.Body.String())
	}
	require.NoError(t, svc.db.Model(&app.AppSandboxConfig{}).Where(app.AppSandboxConfig{AppID: s.testApp.ID}).Count(&sandboxAfter).Error)
	require.Equal(t, sandboxBefore, sandboxAfter)
	for _, configPath := range []string{"configs", "config"} {
		path := fmt.Sprintf("/v1/apps/%s/%s/%s", s.testApp.ID, configPath, next.ID)
		rr = request(http.MethodPatch, path, UpdateAppConfigRequest{State: "authored"})
		require.Equal(t, 201, rr.Code, rr.Body.String())
		rr = request(http.MethodPatch, path, UpdateAppConfigRequest{Status: app.AppConfigStatusActive})
		require.Equal(t, 404, rr.Code, rr.Body.String())
		rr = request(http.MethodPost, path+"/update-installs", UpdateAppConfigInstallsRequest{UpdateAll: true})
		require.Equal(t, 404, rr.Code, rr.Body.String())
		var stored []app.Install
		require.NoError(t, svc.db.Where("id IN ?", []string{first.ID, second.ID}).Find(&stored).Error)
		require.Len(t, stored, 2)
		for _, i := range stored {
			require.Equal(t, current.ID, i.AppConfigID)
		}
	}
	branch := app.AppBranch{OrgID: s.testOrg.ID, AppID: s.testApp.ID, Name: "acme-release"}
	require.NoError(t, svc.db.WithContext(ctx).Create(&branch).Error)
	for _, install := range []*app.Install{first, second} {
		require.NoError(t, svc.db.WithContext(ctx).Create(&app.InstallAppBranchConnection{OrgID: s.testOrg.ID, InstallID: install.ID, AppBranchID: branch.ID, Active: true}).Error)
	}
	branchPath := fmt.Sprintf("/v1/apps/%s/branches/%s", s.testApp.ID, branch.ID)
	rr = request(http.MethodDelete, branchPath, nil)
	require.Equal(t, 404, rr.Code, rr.Body.String())
	var live int64
	require.NoError(t, svc.db.Model(&app.InstallAppBranchConnection{}).Where(app.InstallAppBranchConnection{AppBranchID: branch.ID, Active: true}).Count(&live).Error)
	require.EqualValues(t, 2, live)
	grant(permissions.KindInstall, second.ID, permissions.InstallConfigure)
	rr = request(http.MethodPost, fmt.Sprintf("/v1/apps/%s/configs/%s/update-installs", s.testApp.ID, next.ID), UpdateAppConfigInstallsRequest{InstallIDs: []string{second.ID}})
	require.Equal(t, 200, rr.Code, rr.Body.String())
	for _, tc := range []struct{ id, config string }{{first.ID, current.ID}, {second.ID, next.ID}} {
		var stored app.Install
		require.NoError(t, svc.db.Where(app.Install{ID: tc.id}).Take(&stored).Error)
		require.Equal(t, tc.config, stored.AppConfigID)
	}
	rr = request(http.MethodDelete, branchPath, nil)
	require.Equal(t, 200, rr.Code, rr.Body.String())
	require.NoError(t, svc.db.Model(&app.InstallAppBranchConnection{}).Where(app.InstallAppBranchConnection{AppBranchID: branch.ID, Active: true}).Count(&live).Error)
	require.Zero(t, live)
	bind(permissions.KindApp, sibling.ID, permissions.AppEditor.Ref())
	rr = request(http.MethodPatch, fmt.Sprintf("/v1/apps/%s/configs/%s", s.testApp.ID, next.ID), UpdateAppConfigRequest{Status: app.AppConfigStatusActive})
	require.Equal(t, 404, rr.Code, rr.Body.String())
	bind(permissions.KindApp, s.testApp.ID, permissions.AppEditor.Ref())
	rr = request(http.MethodPatch, fmt.Sprintf("/v1/apps/%s/configs/%s", s.testApp.ID, next.ID), UpdateAppConfigRequest{Status: app.AppConfigStatusActive})
	require.Equal(t, 201, rr.Code, rr.Body.String())
	var saved app.AppConfig
	require.NoError(t, svc.db.Where(app.AppConfig{ID: next.ID}).Take(&saved).Error)
	require.Equal(t, app.AppConfigStatusActive, saved.Status)
}

func (s *AppConfigsTestSuite) TestNativeConfigApplyKeepsCapturedInstalls() {
	t := s.T()
	ctx := cctx.SetOrgIDContext(cctx.SetAccountContext(context.Background(), s.testAcc), s.testOrg.ID)
	current := s.service.Seeder.CreateAppConfig(ctx, t, s.testApp.ID)
	first := s.service.Seeder.CreateInstall(ctx, t, s.testApp)
	next := s.service.Seeder.CreateBareAppConfig(ctx, t, s.testApp.ID)
	var late *app.Install
	const callback = "test:install_after_selection"
	require.NoError(t, s.service.DB.Callback().Query().After("gorm:after_query").Register(callback, func(tx *gorm.DB) {
		if rows, ok := tx.Statement.Dest.(*[]app.Install); ok && len(*rows) == 1 && (*rows)[0].ID == first.ID && late == nil {
			// Commit another matching install after the request has captured its targets.
			late = s.service.Seeder.CreateInstall(ctx, t, s.testApp)
			require.NoError(t, s.service.DB.WithContext(ctx).Model(&app.Install{}).Where(app.Install{ID: late.ID}).Update("app_config_id", current.ID).Error)
		}
	}))
	defer s.service.DB.Callback().Query().Remove(callback)
	rr := s.makeRequestWithBody(http.MethodPost, fmt.Sprintf("/v1/apps/%s/configs/%s/update-installs", s.testApp.ID, next.ID), UpdateAppConfigInstallsRequest{UpdateAll: true})
	require.Equal(t, 200, rr.Code, rr.Body.String())
	require.NotNil(t, late)
	for _, tc := range []struct{ id, config string }{{first.ID, next.ID}, {late.ID, current.ID}} {
		var stored app.Install
		require.NoError(t, s.service.DB.Where(app.Install{ID: tc.id}).Take(&stored).Error)
		require.Equal(t, tc.config, stored.AppConfigID)
	}
}

func (s *AppConfigsTestSuite) TestNativeSandboxBuildKeepsSelectedApp() {
	t := s.T()
	ctx := cctx.SetOrgIDContext(cctx.SetAccountContext(context.Background(), s.testAcc), s.testOrg.ID)
	first := s.service.Seeder.CreateApp(ctx, t)
	second := s.service.Seeder.CreateApp(ctx, t)
	if first.ID > second.ID {
		first, second = second, first
	}
	require.NoError(t, s.service.DB.WithContext(ctx).Model(first).Update("name", second.ID).Error)
	s.service.Seeder.CreateAppConfig(ctx, t, first.ID)
	config := s.service.Seeder.CreateAppConfig(ctx, t, second.ID)
	for _, a := range []*app.App{first, second} {
		require.NoError(t, s.service.DB.WithContext(ctx).Create(&app.Queue{OwnerID: a.ID, OwnerType: "apps"}).Error)
	}
	rr := s.makeRequestWithBody(http.MethodPost, fmt.Sprintf("/v1/apps/%s/sandbox/builds", second.Name), CreateAppSandboxBuildRequest{})
	require.Equal(t, http.StatusCreated, rr.Code, rr.Body.String())
	var build app.AppSandboxBuild
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &build))
	require.Equal(t, second.ID, build.AppID)
	require.Equal(t, config.ID, build.AppConfigID)
	var stored app.AppSandboxBuild
	require.NoError(t, s.service.DB.Where(app.AppSandboxBuild{ID: build.ID}).Take(&stored).Error)
	require.Equal(t, second.ID, stored.AppID)
}

func (s *AppConfigsTestSuite) TestNativeAppChildReadScoping() {
	t := s.T()
	ctx := cctx.SetOrgIDContext(cctx.SetAccountContext(context.Background(), s.testAcc), s.testOrg.ID)
	ownConfig := s.service.Seeder.CreateBareAppConfig(ctx, t, s.testApp.ID)
	sibling := s.service.Seeder.CreateApp(ctx, t)
	siblingConfig := s.service.Seeder.CreateBareAppConfig(ctx, t, sibling.ID)
	_, principal := s.service.Seeder.EnsureAccount(ctx, t)
	role := app.RoleDefinition{
		OrgID: s.testOrg.ID, Title: "Acme app reader",
		Permissions: []permissions.PermissionRef{permissions.AppConfigRead.Ref(), permissions.AppBranchRead.Ref()},
		Scopes:      []permissions.ResourceKind{permissions.KindApp},
	}
	require.NoError(t, s.service.DB.WithContext(ctx).Create(&role).Error)
	require.NoError(t, s.service.DB.WithContext(ctx).Create(&app.RoleBinding{
		OrgID: s.testOrg.ID, PrincipalType: app.BindingPrincipalAccount, PrincipalID: principal.ID,
		RoleID: role.ID, ScopeKind: permissions.KindApp, ScopeID: s.testApp.ID, Source: app.BindingSourceCustomer,
	}).Error)
	router := tests.NewTestRouter(tests.RouterOptions{
		NativeAuth: true, L: s.service.L, DB: s.service.DB, TestOrg: s.testOrg, TestAcc: principal,
	})
	require.NoError(t, s.service.AppsService.RegisterPublicRoutes(router))
	request := func(path string) *httptest.ResponseRecorder {
		rr := httptest.NewRecorder()
		router.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, path, nil))
		return rr
	}
	for alias, configPath := range map[string]string{"v2": "configs", "deprecated": "config"} {
		for refName, ref := range map[string]string{"id": s.testApp.ID, "name": s.testApp.Name} {
			for _, recurse := range []bool{false, true} {
				for name, tc := range map[string]struct {
					config *app.AppConfig
					status int
				}{
					"own":     {ownConfig, http.StatusOK},
					"sibling": {siblingConfig, http.StatusNotFound},
				} {
					s.Run(fmt.Sprintf("config/%s/%s/recurse=%t/%s", alias, refName, recurse, name), func() {
						rr := request(fmt.Sprintf("/v1/apps/%s/%s/%s?recurse=%t", ref, configPath, tc.config.ID, recurse))
						require.Equal(s.T(), tc.status, rr.Code, rr.Body.String())
						if tc.status == http.StatusOK {
							var response app.AppConfig
							require.NoError(s.T(), json.Unmarshal(rr.Body.Bytes(), &response))
							require.Equal(s.T(), ownConfig.ID, response.ID)
							require.Equal(s.T(), s.testApp.ID, response.AppID)
						}
						var stored app.AppConfig
						require.NoError(s.T(), s.service.DB.Where(app.AppConfig{ID: tc.config.ID}).Take(&stored).Error)
						require.Equal(s.T(), tc.config.AppID, stored.AppID)
					})
				}
			}
		}
	}
	createBranchRun := func(appID, name string) (*app.AppBranch, *app.AppBranchRun, *app.InstallGroupRun) {
		branch := &app.AppBranch{OrgID: s.testOrg.ID, AppID: appID, Name: name}
		require.NoError(t, s.service.DB.WithContext(ctx).Create(branch).Error)
		config := &app.AppBranchConfig{OrgID: s.testOrg.ID, AppBranchID: branch.ID}
		require.NoError(t, s.service.DB.WithContext(ctx).Create(config).Error)
		run := &app.AppBranchRun{OrgID: s.testOrg.ID, AppBranchID: branch.ID, AppBranchConfigID: config.ID}
		require.NoError(t, s.service.DB.WithContext(ctx).Create(run).Error)
		group := &app.AppBranchInstallGroup{OrgID: s.testOrg.ID, AppBranchConfigID: config.ID, Name: "acme-group", Order: 1}
		require.NoError(t, s.service.DB.WithContext(ctx).Create(group).Error)
		groupRun := &app.InstallGroupRun{
			OrgID: s.testOrg.ID, AppBranchRunID: run.ID, InstallGroupID: group.ID, InstallGroupName: group.Name,
			Status: app.NewCompositeStatus(ctx, app.StatusPending),
		}
		require.NoError(t, s.service.DB.WithContext(ctx).Create(groupRun).Error)
		return branch, run, groupRun
	}
	ownBranch, ownRun, ownGroupRun := createBranchRun(s.testApp.ID, "acme-main")
	_, otherBranchRun, otherBranchGroupRun := createBranchRun(s.testApp.ID, "acme-release")
	siblingBranch, siblingRun, siblingGroupRun := createBranchRun(sibling.ID, "acme-main")
	otherRun := &app.AppBranchRun{OrgID: s.testOrg.ID, AppBranchID: ownBranch.ID, AppBranchConfigID: ownRun.AppBranchConfigID}
	require.NoError(t, s.service.DB.WithContext(ctx).Create(otherRun).Error)
	for name, tc := range map[string]struct {
		appRef   string
		branchID string
		runID    string
		groupRun *app.InstallGroupRun
		status   int
	}{
		"own":                  {s.testApp.ID, ownBranch.ID, ownRun.ID, ownGroupRun, http.StatusOK},
		"own app alias":        {s.testApp.Name, ownBranch.ID, ownRun.ID, ownGroupRun, http.StatusOK},
		"other run group":      {s.testApp.ID, ownBranch.ID, otherRun.ID, ownGroupRun, http.StatusNotFound},
		"other branch run":     {s.testApp.ID, ownBranch.ID, otherBranchRun.ID, otherBranchGroupRun, http.StatusNotFound},
		"other branch group":   {s.testApp.ID, ownBranch.ID, ownRun.ID, otherBranchGroupRun, http.StatusNotFound},
		"sibling app run":      {s.testApp.ID, ownBranch.ID, siblingRun.ID, siblingGroupRun, http.StatusNotFound},
		"sibling app group":    {s.testApp.ID, ownBranch.ID, ownRun.ID, siblingGroupRun, http.StatusNotFound},
		"sibling app branch":   {s.testApp.ID, siblingBranch.ID, siblingRun.ID, siblingGroupRun, http.StatusNotFound},
		"unauthorized sibling": {sibling.ID, siblingBranch.ID, siblingRun.ID, siblingGroupRun, http.StatusNotFound},
	} {
		s.Run("group run/"+name, func() {
			rr := request(fmt.Sprintf("/v1/apps/%s/branches/%s/runs/%s/install-group-runs/%s", tc.appRef, tc.branchID, tc.runID, tc.groupRun.ID))
			require.Equal(s.T(), tc.status, rr.Code, rr.Body.String())
			if tc.status == http.StatusOK {
				var response app.InstallGroupRun
				require.NoError(s.T(), json.Unmarshal(rr.Body.Bytes(), &response))
				require.Equal(s.T(), ownGroupRun.ID, response.ID)
				require.Equal(s.T(), ownRun.ID, response.AppBranchRunID)
				require.Equal(s.T(), ownGroupRun.InstallGroupID, response.InstallGroup.ID)
			}
			var stored app.InstallGroupRun
			require.NoError(s.T(), s.service.DB.Where(app.InstallGroupRun{ID: tc.groupRun.ID}).Take(&stored).Error)
			require.Equal(s.T(), tc.groupRun.AppBranchRunID, stored.AppBranchRunID)
		})
	}
}

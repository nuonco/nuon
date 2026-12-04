package service

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/nuonco/nuon/pkg/labels"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/installs/helpers"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/apisurface"
	authmw "github.com/nuonco/nuon/services/ctl-api/internal/middlewares/auth"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/global"
	orgmw "github.com/nuonco/nuon/services/ctl-api/internal/middlewares/org"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/account"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/roles"
	"github.com/nuonco/nuon/services/ctl-api/tests"
)

func (s *InstallsServiceTestSuite) TestNativeInstallConsumers() {
	t := s.T()
	s.expectQueueCreation()
	install, hidden := s.createTestInstallWithActiveRunner(), s.createTestInstall()
	run := app.InstallSandboxRun{InstallID: install.ID, AppSandboxConfigID: install.AppSandboxConfigID}
	require.NoError(t, s.deps.DB.WithContext(s.ctx).Create(&run).Error)
	hiddenRun := app.InstallSandboxRun{InstallID: hidden.ID, AppSandboxConfigID: hidden.AppSandboxConfigID}
	require.NoError(t, s.deps.DB.WithContext(s.ctx).Create(&hiddenRun).Error)
	component := s.getSeededComponent(app.ComponentTypeHelmChart)
	var ccc app.ComponentConfigConnection
	require.NoError(t, s.deps.DB.Where(app.ComponentConfigConnection{ComponentID: component.ID, AppConfigID: s.testAppConfig.ID}).First(&ccc).Error)
	branch := &app.AppBranch{AppID: s.testApp.ID, OrgID: s.testOrg.ID, Name: fmt.Sprintf("acme-%d", time.Now().UnixNano())}
	require.NoError(t, s.deps.DB.WithContext(s.ctx).Create(branch).Error)
	branchConfig := &app.AppBranchConfig{AppBranchID: branch.ID, ComponentIDs: []string{component.ID},
		InstallGroups: []app.AppBranchInstallGroup{{OrgID: s.testOrg.ID, Name: "canary", Order: 0, Default: true}}}
	require.NoError(t, s.deps.DB.WithContext(s.ctx).Create(branchConfig).Error)
	s.connectInstallToBranch(install, branch)
	s.deps.Seeder.CreateInstallComponent(s.ctx, t, install.ID, component.ID)
	otherBranch := &app.AppBranch{AppID: s.testApp.ID, OrgID: s.testOrg.ID, Name: fmt.Sprintf("acme-other-%d", time.Now().UnixNano())}
	require.NoError(t, s.deps.DB.WithContext(s.ctx).Create(otherBranch).Error)
	otherConfig := &app.AppBranchConfig{AppBranchID: otherBranch.ID}
	require.NoError(t, s.deps.DB.WithContext(s.ctx).Create(otherConfig).Error)
	branchBuild := func(branchID, configID string) *app.ComponentBuild {
		run := &app.AppBranchRun{OrgID: s.testOrg.ID, AppBranchID: branchID, AppBranchConfigID: configID,
			AppConfigID: s.testAppConfig.ID, RunType: app.AppBranchRunTypeGit}
		require.NoError(t, s.deps.DB.WithContext(s.ctx).Create(run).Error)
		build := s.deps.Seeder.CreateComponentBuild(s.ctx, t, ccc.ID)
		require.NoError(t, s.deps.DB.Model(build).Update("app_branch_run_id", run.ID).Error)
		return build
	}
	build := branchBuild(branch.ID, branchConfig.ID)
	otherBranchBuild := branchBuild(otherBranch.ID, otherConfig.ID)
	uninstalled := s.getSeededComponent(app.ComponentTypeTerraformModule)
	previewRun := &app.AppBranchRun{OrgID: s.testOrg.ID, AppBranchID: branch.ID, AppBranchConfigID: branchConfig.ID,
		AppConfigID: s.testAppConfig.ID, RunType: app.AppBranchRunTypeGitPreview}
	require.NoError(t, s.deps.DB.WithContext(s.ctx).Create(previewRun).Error)
	previewBuild := s.deps.Seeder.CreateComponentBuild(s.ctx, t, ccc.ID)
	require.NoError(t, s.deps.DB.Model(previewBuild).Update("app_branch_run_id", previewRun.ID).Error)
	historyPaths := []string{"/v1/installs/sandbox-runs/" + run.ID, "/v1/installs/stacks/" + install.InstallStack.ID}
	for _, item := range []struct {
		install     *app.Install
		name, label string
	}{
		{install, "z-visible", "visible"}, {hidden, "a-hidden", "hidden"},
	} {
		require.NoError(t, s.deps.DB.Model(&app.Install{}).Where(app.Install{ID: item.install.ID}).Updates(map[string]any{
			"name": item.name, "labels": labels.Labels{item.label: "yes"},
		}).Error)
		item.install.Name = item.name
	}
	_, principal := s.deps.Seeder.EnsureAccount(s.ctx, t)
	token := s.deps.Seeder.CreateToken(s.ctx, t, principal, time.Now().Add(time.Hour))
	bind := func(roleID string, kind permissions.ResourceKind, id string) *app.RoleBinding {
		binding := &app.RoleBinding{OrgID: s.testOrg.ID, PrincipalType: app.BindingPrincipalAccount, PrincipalID: principal.ID,
			RoleID: roleID, ScopeKind: kind, ScopeID: id, Source: app.BindingSourceCustomer}
		require.NoError(t, s.deps.DB.WithContext(s.ctx).Create(binding).Error)
		return binding
	}
	grant := func(kind permissions.ResourceKind, id string, operation permissions.OperationID) *app.RoleBinding {
		role := app.RoleDefinition{OrgID: s.testOrg.ID, Title: "Acme operator", Permissions: []permissions.PermissionRef{operation.Ref()}, Scopes: []permissions.ResourceKind{kind}}
		require.NoError(t, s.deps.DB.WithContext(s.ctx).Create(&role).Error)
		return bind(role.ID, kind, id)
	}
	standard := func(key roles.Key) *app.RoleBinding {
		role, err := authz.New(authz.Params{DB: s.deps.DB}).StandardRole(s.ctx, s.testOrg.ID, key)
		require.NoError(t, err)
		return bind(role.ID, permissions.KindInstall, install.ID)
	}
	reader := standard(roles.InstallReader)
	svc := s.installsService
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
	base := "/v1/installs/" + install.ID
	for _, path := range historyPaths {
		rr := request("GET", path, nil)
		require.Equal(t, 200, rr.Code, rr.Body.String())
	}
	rr := request("GET", base+"/sandbox-runs/"+hiddenRun.ID, nil)
	require.Equal(t, 404, rr.Code, rr.Body.String())
	for name, path := range map[string]string{
		"point alias": "/v1/installs/" + install.Name,
		"org page":    "/v1/installs?limit=1&include_components=false",
		"app page":    "/v1/apps/" + s.testApp.ID + "/installs?limit=1",
		"health":      "/v1/installs/health",
		"fleet":       "/v1/apps/" + s.testApp.ID + "/fleet",
		"fleet page":  "/v1/apps/" + s.testApp.ID + "/fleet/installs?limit=1",
	} {
		s.Run(name, func() {
			rr := request("GET", path, nil)
			require.Equal(s.T(), 200, rr.Code, rr.Body.String())
			require.Contains(s.T(), rr.Body.String(), install.ID)
			require.NotContains(s.T(), rr.Body.String(), hidden.ID)
		})
	}
	rr = request("GET", "/v1/installs/label-keys", nil)
	require.Equal(t, 200, rr.Code, rr.Body.String())
	require.JSONEq(t, `{"visible":["yes"]}`, rr.Body.String())
	rr = request("GET", "/v1/installs?limit=1&offset=1&include_components=false", nil)
	require.Equal(t, 200, rr.Code, rr.Body.String())
	require.JSONEq(t, `[]`, rr.Body.String())
	rr = request("GET", "/v1/apps/"+s.testApp.ID+"/fleet", nil)
	var fleet AppFleetResponse
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &fleet))
	require.EqualValues(t, 1, fleet.Summary.Total)
	for _, path := range []string{base + "/components", base + "/inputs", base + "/input-config", base + "/deployments", base + "/config-versions", base + "/events"} {
		rr := request("GET", path, nil)
		require.Equal(t, 200, rr.Code, rr.Body.String())
	}
	rr = request("GET", base+"/components/"+component.ID+"/builds", nil)
	require.Equal(t, 200, rr.Code, rr.Body.String())
	require.Contains(t, rr.Body.String(), build.ID)
	require.NotContains(t, rr.Body.String(), previewBuild.ID)
	require.NotContains(t, rr.Body.String(), otherBranchBuild.ID)
	rr = request("GET", base+"/components/"+uninstalled.ID+"/builds", nil)
	require.Equal(t, 404, rr.Code, rr.Body.String())
	for name, tc := range map[string]struct {
		method, path string
		body         any
	}{
		"configure":  {"PATCH", base, map[string]string{"name": "not-allowed"}},
		"execute":    {"POST", base + "/reprovision", nil},
		"administer": {"POST", base + "/forget", nil},
		"delete":     {"DELETE", base, nil},
		"credential": {"POST", base + "/runner-bootstrap-token", nil},
		"collector":  {"POST", base + "/telemetry/collector", nil},
		"sibling":    {"GET", "/v1/installs/" + hidden.ID, nil},
		"branches":   {"GET", base + "/app-branches", nil},
	} {
		s.Run(name, func() {
			rr := request(tc.method, tc.path, tc.body)
			require.Equal(s.T(), 404, rr.Code, rr.Body.String())
		})
	}
	require.Empty(t, tests.GetQueueSignals(t, s.deps.DB))
	var stored app.Install
	require.NoError(t, s.deps.DB.First(&stored, "id = ?", install.ID).Error)
	require.Equal(t, install.Name, stored.Name)

	require.NoError(t, s.deps.DB.Delete(reader).Error)
	configure := grant(permissions.KindInstall, install.ID, permissions.InstallConfigure)
	rr = request("PATCH", base, map[string]string{"name": "configured"})
	require.Equal(t, 200, rr.Code, rr.Body.String())
	require.NoError(t, s.deps.DB.First(&stored, "id = ?", install.ID).Error)
	require.Equal(t, "configured", stored.Name)
	rr = request("GET", base+"/app-branches", nil)
	require.Equal(t, 200, rr.Code, rr.Body.String())
	var branches []app.AppBranch
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &branches))
	require.Len(t, branches, 2)
	require.Equal(t, branch.ID, branches[0].ID)
	require.Equal(t, "canary", branches[0].Configs[0].InstallGroups[0].Name)
	require.NotContains(t, rr.Body.String(), "component_ids")
	for _, path := range []string{base + "/reprovision", base + "/forget"} {
		rr = request("POST", path, nil)
		require.Equal(t, 404, rr.Code, rr.Body.String())
	}
	require.NoError(t, s.deps.DB.Delete(configure).Error)
	execute := grant(permissions.KindInstall, install.ID, permissions.InstallExecute)
	rr = request("POST", base+"/reprovision", map[string]any{"plan_only": true})
	require.Equal(t, 201, rr.Code, rr.Body.String())
	var response app.WorkflowResponse
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &response))
	var workflow app.Workflow
	require.NoError(t, s.deps.DB.First(&workflow, "id = ?", response.WorkflowID).Error)
	require.Equal(t, install.ID, workflow.OwnerID)
	require.Equal(t, app.WorkflowTypeReprovision, workflow.Type)
	rr = request("PATCH", base, map[string]string{"name": "not-allowed"})
	require.Equal(t, 404, rr.Code, rr.Body.String())
	rr = request("POST", "/v1/installs/"+hidden.ID+"/reprovision", nil)
	require.Equal(t, 404, rr.Code, rr.Body.String())
	rr = request("DELETE", base, nil)
	require.Equal(t, 404, rr.Code, rr.Body.String())
	require.NoError(t, s.deps.DB.Delete(execute).Error)

	administer := grant(permissions.KindInstall, install.ID, permissions.InstallAdminister)
	for name, body := range map[string]any{
		"ordinary": nil, "idempotent": map[string]string{"request_id": "acme-delete-install"},
	} {
		s.Run(name, func() {
			var before, after int64
			query := s.deps.DB.Model(&app.Workflow{}).Where(app.Workflow{OwnerID: install.ID, Type: app.WorkflowTypeDeprovision})
			require.NoError(s.T(), query.Count(&before).Error)
			rr := request("DELETE", base, body)
			require.Equal(s.T(), 404, rr.Code, rr.Body.String())
			require.NoError(s.T(), query.Count(&after).Error)
			require.Equal(s.T(), before, after)
		})
	}
	execute = grant(permissions.KindInstall, install.ID, permissions.InstallExecute)
	for name, body := range map[string]any{
		"ordinary": nil, "idempotent": map[string]string{"request_id": "acme-delete-install"},
	} {
		s.Run("combined "+name, func() {
			rr := request("DELETE", base, body)
			require.Equal(s.T(), 200, rr.Code, rr.Body.String())
			var response app.WorkflowResponse
			require.NoError(s.T(), json.Unmarshal(rr.Body.Bytes(), &response))
			var workflow app.Workflow
			require.NoError(s.T(), s.deps.DB.Where(app.Workflow{ID: response.WorkflowID}).Take(&workflow).Error)
			require.Equal(s.T(), install.ID, workflow.OwnerID)
			require.Equal(s.T(), app.WorkflowTypeDeprovision, workflow.Type)
		})
	}
	require.NoError(t, s.deps.DB.Delete(execute).Error)
	require.NoError(t, s.deps.DB.Delete(administer).Error)

	editor := standard(roles.InstallEditor)
	rr = request("POST", base+"/deprovision", map[string]any{"plan_only": true})
	require.Equal(t, 201, rr.Code, rr.Body.String())
	for _, path := range []string{base + "/forget", base + "/runner-bootstrap-token", base + "/telemetry/collector"} {
		rr = request("POST", path, nil)
		require.Equal(t, 404, rr.Code, rr.Body.String())
	}
	require.NoError(t, s.deps.DB.Delete(editor).Error)
	admin := standard(roles.InstallAdmin)
	rr = request("POST", base+"/forget", nil)
	require.Equal(t, 200, rr.Code, rr.Body.String())
	var remaining int64
	require.NoError(t, s.deps.DB.Model(&app.Install{}).Where(app.Install{ID: install.ID}).Count(&remaining).Error)
	require.Zero(t, remaining)
	require.NoError(t, s.deps.DB.Delete(admin).Error)
	grant(permissions.KindApp, s.testApp.ID, permissions.InstallHistoryRead)
	grant(permissions.KindApp, s.testApp.ID, permissions.InstallConfigRead)
	for _, path := range historyPaths {
		rr = request("GET", path, nil)
		require.Equal(t, 404, rr.Code, rr.Body.String())
	}
	orgReader, err := authz.New(authz.Params{DB: s.deps.DB}).StandardRole(s.ctx, s.testOrg.ID, roles.OrgReader)
	require.NoError(t, err)
	orgBinding := bind(orgReader.ID, permissions.KindOrg, s.testOrg.ID)
	for _, path := range historyPaths {
		rr = request("GET", path, nil)
		require.Equal(t, 200, rr.Code, rr.Body.String())
	}
	require.NoError(t, s.deps.DB.Delete(orgBinding).Error)

	creation := grant(permissions.KindApp, s.testApp.ID, permissions.InstallCreate)
	for name, path := range map[string]string{"body app": "/v1/installs", "path app": "/v1/apps/" + s.testApp.ID + "/installs"} {
		s.Run(name, func() {
			body := CreateInstallV2Request{AppID: s.testApp.ID, CreateInstallParams: helpers.CreateInstallParams{Name: fmt.Sprintf("created-%d", time.Now().UnixNano()), AWSAccount: &helpers.CreateInstallAWSAccountParams{Region: "us-west-2"}}}
			rr := request("POST", path, body)
			require.Equal(s.T(), 201, rr.Code, rr.Body.String())
			var created app.Install
			require.NoError(s.T(), json.Unmarshal(rr.Body.Bytes(), &created))
			require.Equal(s.T(), s.testApp.ID, created.AppID)
			require.Equal(s.T(), s.testOrg.ID, created.OrgID)
		})
	}
	require.NoError(t, s.deps.DB.Delete(creation).Error)
}

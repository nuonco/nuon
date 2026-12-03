package service

import (
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/stretchr/testify/require"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/tests"
)

func (s *ComponentsServiceTestSuite) grantNative(kind permissions.ResourceKind, id string, ops ...permissions.OperationID) {
	s.T().Helper()
	refs := make([]permissions.PermissionRef, len(ops))
	for i, op := range ops {
		refs[i] = op.Ref()
	}
	role := app.RoleDefinition{OrgID: s.testOrg.ID, Title: "Acme component operator", Permissions: refs, Scopes: []permissions.ResourceKind{kind}}
	require.NoError(s.T(), s.deps.DB.WithContext(s.ctx).Create(&role).Error)
	require.NoError(s.T(), s.deps.DB.WithContext(s.ctx).Create(&app.RoleBinding{OrgID: s.testOrg.ID, PrincipalType: app.BindingPrincipalAccount,
		PrincipalID: s.testAcc.ID, RoleID: role.ID, ScopeKind: kind, ScopeID: id, Source: app.BindingSourceCustomer}).Error)
}

func (s *ComponentsServiceTestSuite) TestNativeComponentAndBuildCollections() {
	t := s.T()
	cmp := s.getSeededComponent(app.ComponentTypeHelmChart)
	sibling := s.getSeededComponent(app.ComponentTypeTerraformModule)
	config := s.getSeededConfigConnection(cmp.ID)
	visibleBuild := s.deps.Seeder.CreateComponentBuild(s.ctx, t, config.ID)
	hiddenBuild := s.deps.Seeder.CreateComponentBuild(s.ctx, t, config.ID)
	noConfigs := s.createComponent(s.testApp.ID, app.ComponentTypeHelmChart)
	require.NoError(t, s.deps.DB.WithContext(s.ctx).Model(cmp).Update("labels", map[string]string{"visible": "yes"}).Error)
	require.NoError(t, s.deps.DB.WithContext(s.ctx).Model(sibling).Update("labels", map[string]string{"hidden": "yes"}).Error)
	require.NoError(t, s.deps.DB.Where(app.RoleBinding{PrincipalID: s.testAcc.ID}).Delete(&app.RoleBinding{}).Error)
	s.grantNative(permissions.KindComponent, cmp.ID, permissions.ComponentInspect)
	s.grantNative(permissions.KindComponentBuild, visibleBuild.ID, permissions.ComponentBuildInspect)
	for name, tc := range map[string]struct {
		path   string
		status int
		id     string
	}{
		"component alias":          {fmt.Sprintf("/v1/apps/%s/component/%s", s.testApp.Name, cmp.Name), 200, cmp.ID},
		"sibling component denied": {fmt.Sprintf("/v1/apps/%s/component/%s", s.testApp.ID, sibling.ID), 404, ""},
		"visible build":            {fmt.Sprintf("/v1/apps/%s/components/%s/builds/%s", s.testApp.ID, cmp.ID, visibleBuild.ID), 200, visibleBuild.ID},
		"hidden newer build":       {fmt.Sprintf("/v1/apps/%s/components/%s/builds/%s", s.testApp.ID, cmp.ID, hiddenBuild.ID), 404, ""},
		"wrong parent":             {fmt.Sprintf("/v1/apps/%s/components/%s/builds/%s", s.testApp.ID, sibling.ID, visibleBuild.ID), 404, ""},
		"latest visible":           {fmt.Sprintf("/v1/apps/%s/components/%s/builds/latest", s.testApp.ID, cmp.ID), 200, visibleBuild.ID},
	} {
		s.Run(name, func() {
			rr := s.makeRequest(http.MethodGet, tc.path, nil)
			require.Equal(s.T(), tc.status, rr.Code, rr.Body.String())
			if tc.id != "" {
				var body struct {
					ID string `json:"id"`
				}
				require.NoError(s.T(), json.Unmarshal(rr.Body.Bytes(), &body))
				require.Equal(s.T(), tc.id, body.ID)
			}
		})
	}
	for _, path := range []string{"/v1/components?limit=1", fmt.Sprintf("/v1/apps/%s/components?limit=1", s.testApp.ID)} {
		rr := s.makeRequest(http.MethodGet, path, nil)
		require.Equal(t, 200, rr.Code, rr.Body.String())
		var items []app.Component
		require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &items))
		require.Len(t, items, 1)
		require.Equal(t, cmp.ID, items[0].ID)
	}
	rr := s.makeRequest(http.MethodGet, fmt.Sprintf("/v1/apps/%s/components/label-keys", s.testApp.ID), nil)
	require.Equal(t, 200, rr.Code, rr.Body.String())
	var labels map[string][]string
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &labels))
	require.Equal(t, map[string][]string{"visible": {"yes"}}, labels)
	rr = s.makeRequest(http.MethodGet, fmt.Sprintf("/v1/apps/%s/components/%s/builds", s.testApp.ID, cmp.ID), nil)
	require.Equal(t, 200, rr.Code, rr.Body.String())
	var builds []app.ComponentBuild
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &builds))
	require.Len(t, builds, 1)
	require.Equal(t, visibleBuild.ID, builds[0].ID)
	otherApp := s.deps.Seeder.CreateApp(s.ctx, t)
	for _, path := range []string{
		fmt.Sprintf("/v1/apps/%s/components/%s/builds", s.testApp.ID, noConfigs.ID),
		fmt.Sprintf("/v1/apps/%s/components/%s/builds/latest", s.testApp.ID, noConfigs.ID),
		fmt.Sprintf("/v1/apps/%s/components", otherApp.ID),
		fmt.Sprintf("/v1/apps/%s/components/label-keys", otherApp.ID),
	} {
		rr = s.makeRequest(http.MethodGet, path, nil)
		require.Equal(t, 404, rr.Code, path)
	}
}

func (s *ComponentsServiceTestSuite) TestNativeBuildAllChecksCompleteSet() {
	t := s.T()
	cmp := s.getSeededComponent(app.ComponentTypeHelmChart)
	require.NoError(t, s.deps.DB.Where(app.RoleBinding{PrincipalID: s.testAcc.ID}).Delete(&app.RoleBinding{}).Error)
	s.grantNative(permissions.KindApp, s.testApp.ID, permissions.AppComponentsBuild)
	s.grantNative(permissions.KindComponent, cmp.ID, permissions.ComponentBuildCreate)
	var before int64
	require.NoError(t, s.deps.DB.Model(&app.ComponentBuild{}).Where(app.ComponentBuild{OrgID: s.testOrg.ID}).Count(&before).Error)
	path := fmt.Sprintf("/v1/apps/%s/components/build-all", s.testApp.ID)
	rr := s.makeRequest(http.MethodPost, path, nil)
	require.Equal(t, 404, rr.Code, rr.Body.String())
	var after int64
	require.NoError(t, s.deps.DB.Model(&app.ComponentBuild{}).Where(app.ComponentBuild{OrgID: s.testOrg.ID}).Count(&after).Error)
	require.Equal(t, before, after)
	require.Empty(t, tests.GetQueueSignals(t, s.deps.DB))
	s.grantNative(permissions.KindApp, s.testApp.ID, permissions.ComponentBuildCreate)
	rr = s.makeRequest(http.MethodPost, path, nil)
	require.Equal(t, 201, rr.Code, rr.Body.String())
	var builds []app.ComponentBuild
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &builds))
	require.Len(t, builds, len(s.testAppConfig.ComponentConfigConnections))
}

func (s *ComponentsServiceTestSuite) TestNativeBuildAncestryUsesForeignKeys() {
	t := s.T()
	otherApp := s.deps.Seeder.CreateApp(s.ctx, t)
	first := s.createComponent(s.testApp.ID, app.ComponentTypeHelmChart)
	second := s.createComponent(otherApp.ID, app.ComponentTypeHelmChart)
	if first.ID > second.ID {
		first, second = second, first
	}
	require.NoError(t, s.deps.DB.WithContext(s.ctx).Model(first).Update("name", second.ID).Error)
	config := s.deps.Seeder.CreateBareAppConfig(s.ctx, t, second.AppID)
	connection := s.deps.Seeder.CreateHelmComponentConfigConnection(s.ctx, t, second.ID, config.ID)
	build := s.deps.Seeder.CreateComponentBuild(s.ctx, t, connection.ID)
	require.NoError(t, s.deps.DB.Where(app.RoleBinding{PrincipalID: s.testAcc.ID}).Delete(&app.RoleBinding{}).Error)
	s.grantNative(permissions.KindApp, first.AppID, permissions.ComponentBuildInspect, permissions.ComponentBuildCancel)
	for name, tc := range map[string]struct{ method, path string }{
		"inspect": {http.MethodGet, "/v1/components/builds/" + build.ID},
		"cancel":  {http.MethodPost, fmt.Sprintf("/v1/apps/%s/components/%s/builds/%s/cancel", second.AppID, second.ID, build.ID)},
	} {
		s.Run(name, func() {
			rr := s.makeRequest(tc.method, tc.path, nil)
			require.Equal(s.T(), 404, rr.Code, rr.Body.String())
		})
	}
}

func (s *ComponentsServiceTestSuite) TestNativeConfigAuthoringRequiresBuildAndAutomation() {
	t := s.T()
	cmp := s.createComponent(s.testApp.ID, app.ComponentTypeTerraformModule)
	require.NoError(t, s.deps.DB.Where(app.RoleBinding{PrincipalID: s.testAcc.ID}).Delete(&app.RoleBinding{}).Error)
	s.grantNative(permissions.KindComponent, cmp.ID, permissions.ComponentConfigWrite)
	request := CreateTerraformModuleComponentConfigRequest{AppConfigID: s.testAppConfig.ID,
		Variables: map[string]*string{}, EnvVars: map[string]*string{},
		basicVCSConfigRequest: basicVCSConfigRequest{PublicGitVCSConfig: &PublicGitVCSConfigRequest{Repo: "acme/example", Directory: ".", Branch: "main"}}}
	path := fmt.Sprintf("/v1/apps/%s/components/%s/configs/terraform-module", s.testApp.ID, cmp.ID)
	rr := s.makeRequest(http.MethodPost, path, request)
	require.Equal(t, 404, rr.Code, rr.Body.String())
	s.grantNative(permissions.KindComponent, cmp.ID, permissions.ComponentBuildCreate)
	rr = s.makeRequest(http.MethodPost, path, request)
	require.Equal(t, 201, rr.Code, rr.Body.String())
	tests.ClearQueueSignals(t, s.deps.DB)
	request.PublicGitVCSConfig = nil
	request.ConnectedGithubVCSConfig = &ConnectedGithubVCSConfigRequest{Repo: "acme/example", Directory: ".", Branch: "main"}
	for _, path := range []string{path, fmt.Sprintf("/v1/components/%s/configs/terraform-module", cmp.ID)} {
		rr = s.makeRequest(http.MethodPost, path, request)
		require.Equal(t, 404, rr.Code, rr.Body.String())
	}
	var count int64
	require.NoError(t, s.deps.DB.Model(&app.ComponentConfigConnection{}).Where(app.ComponentConfigConnection{ComponentID: cmp.ID}).Count(&count).Error)
	require.EqualValues(t, 1, count)
	require.Empty(t, tests.GetQueueSignals(t, s.deps.DB))
}

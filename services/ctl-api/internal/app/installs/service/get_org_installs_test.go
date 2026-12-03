package service

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	cloudconnectionsservice "github.com/nuonco/nuon/services/ctl-api/internal/app/cloud-connections/service"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/tests"
)

func (s *InstallsServiceTestSuite) TestGetOrgInstallsEmpty() {
	rr := s.makeRequest(http.MethodGet, "/v1/installs", nil)
	require.Equal(s.T(), http.StatusOK, rr.Code)

	var resp []app.Install
	require.NoError(s.T(), json.Unmarshal(rr.Body.Bytes(), &resp))
	assert.Empty(s.T(), resp)
}

func (s *InstallsServiceTestSuite) TestCloudConnectionLiveInstallReferences() {
	role := app.RoleDefinition{OrgID: s.testOrg.ID, Title: "Acme connection management", Description: "Read and delete cloud connections",
		Permissions: []permissions.PermissionRef{permissions.CloudConnectionRead.Ref(), permissions.CloudConnectionDelete.Ref()}, Scopes: []permissions.ResourceKind{permissions.KindOrg}}
	require.NoError(s.T(), s.deps.DB.WithContext(s.ctx).Create(&role).Error)
	require.NoError(s.T(), s.deps.DB.WithContext(s.ctx).Create(&app.RoleBinding{OrgID: s.testOrg.ID,
		PrincipalType: app.BindingPrincipalAccount, PrincipalID: s.testAcc.ID, RoleID: role.ID,
		ScopeKind: permissions.KindOrg, ScopeID: s.testOrg.ID, Source: app.BindingSourceCustomer}).Error)
	router := tests.NewTestRouter(tests.RouterOptions{L: s.deps.L, DB: s.deps.DB, TestOrg: s.testOrg, TestAcc: s.testAcc, NativeAuth: true})
	connections, err := cloudconnectionsservice.New(cloudconnectionsservice.Params{DB: s.deps.DB, Helpers: s.deps.CCHelpers})
	require.NoError(s.T(), err)
	require.NoError(s.T(), connections.RegisterPublicRoutes(router))
	connectionRequest := func(method, path string) *httptest.ResponseRecorder {
		rr := httptest.NewRecorder()
		router.ServeHTTP(rr, httptest.NewRequest(method, path, nil))
		return rr
	}
	for name, tt := range map[string]struct {
		liveInstalls int
		wantStatus   int
	}{
		"live and forgotten": {liveInstalls: 1, wantStatus: http.StatusConflict},
		"only forgotten":     {wantStatus: http.StatusNoContent},
	} {
		s.Run(name, func() {
			connection := &app.CloudConnection{
				Name: "acme", Platform: app.CloudPlatformAWS, TargetID: "123456789012",
				Principal: fmt.Sprintf("arn:aws:iam::123456789012:role/acme-%d", tt.liveInstalls), Preset: app.CloudConnectionPresetStacks,
			}
			require.NoError(s.T(), s.deps.DB.WithContext(s.ctx).Create(connection).Error)
			for i := 0; i <= tt.liveInstalls; i++ {
				install := s.createTestInstall()
				require.NoError(s.T(), s.deps.DB.WithContext(s.ctx).Model(&app.Install{}).Where(app.Install{ID: install.ID}).Update("cloud_connection_id", connection.ID).Error)
				if i == 0 {
					require.NoError(s.T(), s.deps.DB.WithContext(s.ctx).Delete(install).Error)
				}
			}
			rr := s.makeRequest(http.MethodGet, "/v1/installs?cloud_connection_id="+connection.ID, nil)
			require.Equal(s.T(), http.StatusOK, rr.Code, rr.Body.String())
			var installs []app.Install
			require.NoError(s.T(), json.Unmarshal(rr.Body.Bytes(), &installs))
			require.Len(s.T(), installs, tt.liveInstalls)
			path := "/v1/cloud-connections/" + connection.ID
			rr = connectionRequest(http.MethodGet, path)
			require.Equal(s.T(), http.StatusOK, rr.Code, rr.Body.String())
			var response struct {
				UsedBy struct{ Installs int } `json:"used_by"`
			}
			require.NoError(s.T(), json.Unmarshal(rr.Body.Bytes(), &response))
			require.Equal(s.T(), tt.liveInstalls, response.UsedBy.Installs)
			rr = connectionRequest(http.MethodDelete, path)
			require.Equal(s.T(), tt.wantStatus, rr.Code, rr.Body.String())
			var stored app.CloudConnection
			require.NoError(s.T(), s.deps.DB.Unscoped().First(&stored, "id = ?", connection.ID).Error)
			if tt.liveInstalls > 0 {
				require.Contains(s.T(), rr.Body.String(), "This connection is used by 1 install")
				require.Zero(s.T(), stored.DeletedAt)
			} else {
				require.NotZero(s.T(), stored.DeletedAt)
				replacement := &app.CloudConnection{Name: stored.Name, Platform: stored.Platform, TargetID: stored.TargetID, Principal: stored.Principal, Preset: stored.Preset}
				require.NoError(s.T(), s.deps.DB.WithContext(s.ctx).Create(replacement).Error)
			}
		})
	}
}

func (s *InstallsServiceTestSuite) TestGetOrgInstallsReturnsList() {
	s.createTestInstall()
	s.createTestInstall()

	rr := s.makeRequest(http.MethodGet, "/v1/installs", nil)
	require.Equal(s.T(), http.StatusOK, rr.Code)

	var resp []app.Install
	require.NoError(s.T(), json.Unmarshal(rr.Body.Bytes(), &resp))
	assert.Len(s.T(), resp, 2)
}

func (s *InstallsServiceTestSuite) TestGetOrgInstallsCanExcludeComponents() {
	install := s.createTestInstall()
	component := s.deps.Seeder.CreateComponent(s.ctx, s.T(), s.testApp.ID, app.ComponentTypeHelmChart)
	s.deps.Seeder.CreateInstallComponent(s.ctx, s.T(), install.ID, component.ID)

	rr := s.makeRequest(http.MethodGet, "/v1/installs?include_components=false", nil)
	require.Equal(s.T(), http.StatusOK, rr.Code)

	var resp []app.Install
	require.NoError(s.T(), json.Unmarshal(rr.Body.Bytes(), &resp))
	require.Len(s.T(), resp, 1)
	assert.Nil(s.T(), resp[0].InstallComponents)
}

func (s *InstallsServiceTestSuite) TestGetOrgInstallsReturnsAllComponentsGroupedByInstall() {
	firstInstall := s.createTestInstall()
	secondInstall := s.createTestInstall()

	configConnection := s.testAppConfig.ComponentConfigConnections[0]
	firstInstallComponent := s.deps.Seeder.CreateInstallComponent(s.ctx, s.T(), firstInstall.ID, configConnection.ComponentID)
	build := s.deps.Seeder.CreateComponentBuild(s.ctx, s.T(), configConnection.ID)
	s.deps.Seeder.CreateInstallDeploy(s.ctx, s.T(), firstInstallComponent.ID, build.ID)

	for range 10 {
		component := s.deps.Seeder.CreateComponent(s.ctx, s.T(), s.testApp.ID, app.ComponentTypeHelmChart)
		s.deps.Seeder.CreateInstallComponent(s.ctx, s.T(), firstInstall.ID, component.ID)
	}
	secondComponent := s.deps.Seeder.CreateComponent(s.ctx, s.T(), s.testApp.ID, app.ComponentTypeTerraformModule)
	s.deps.Seeder.CreateInstallComponent(s.ctx, s.T(), secondInstall.ID, secondComponent.ID)

	rr := s.makeRequest(http.MethodGet, "/v1/installs", nil)
	require.Equal(s.T(), http.StatusOK, rr.Code)

	var resp []app.Install
	require.NoError(s.T(), json.Unmarshal(rr.Body.Bytes(), &resp))
	require.Len(s.T(), resp, 2)

	first := findInstallByID(resp, firstInstall.ID)
	require.NotNil(s.T(), first)
	require.Len(s.T(), first.InstallComponents, 11)
	for _, installComponent := range first.InstallComponents {
		assert.Equal(s.T(), firstInstall.ID, installComponent.InstallID)
		assert.NotEmpty(s.T(), installComponent.Component.Name)
	}

	second := findInstallByID(resp, secondInstall.ID)
	require.NotNil(s.T(), second)
	require.Len(s.T(), second.InstallComponents, 1)
	assert.Equal(s.T(), secondComponent.ID, second.InstallComponents[0].ComponentID)
	assert.Equal(s.T(), secondComponent.Name, second.InstallComponents[0].Component.Name)

	for _, installComponent := range first.InstallComponents {
		if installComponent.ID == firstInstallComponent.ID {
			require.Len(s.T(), installComponent.InstallDeploys, 1)
			assert.Equal(s.T(), build.ID, installComponent.InstallDeploys[0].ComponentBuildID)
			return
		}
	}
	s.T().Fatalf("install component %s not found", firstInstallComponent.ID)
}

func (s *InstallsServiceTestSuite) TestGetOrgInstallsSearch() {
	install := s.createTestInstall()

	path := fmt.Sprintf("/v1/installs?q=%s", install.Name)
	rr := s.makeRequest(http.MethodGet, path, nil)
	require.Equal(s.T(), http.StatusOK, rr.Code)

	var resp []app.Install
	require.NoError(s.T(), json.Unmarshal(rr.Body.Bytes(), &resp))
	require.Len(s.T(), resp, 1)
	assert.Equal(s.T(), install.ID, resp[0].ID)
}

func (s *InstallsServiceTestSuite) TestGetOrgInstallsSearchByBranchName() {
	connected := s.createTestInstall()
	s.createTestInstall()

	branch := &app.AppBranch{
		AppID: s.testApp.ID,
		OrgID: s.testOrg.ID,
		Name:  "release-candidate",
	}
	require.NoError(s.T(), s.deps.DB.WithContext(s.ctx).Create(branch).Error)
	s.connectInstallToBranch(connected, branch)

	path := fmt.Sprintf("/v1/installs?q=%s", branch.Name)
	rr := s.makeRequest(http.MethodGet, path, nil)
	require.Equal(s.T(), http.StatusOK, rr.Code)

	var resp []app.Install
	require.NoError(s.T(), json.Unmarshal(rr.Body.Bytes(), &resp))
	require.Len(s.T(), resp, 1)
	assert.Equal(s.T(), connected.ID, resp[0].ID)
}

func (s *InstallsServiceTestSuite) TestGetOrgInstallsFiltersByBranchNames() {
	onMain := s.createTestInstall()
	onRelease := s.createTestInstall()
	unconnected := s.createTestInstall()

	main := &app.AppBranch{AppID: s.testApp.ID, OrgID: s.testOrg.ID, Name: "main"}
	release := &app.AppBranch{AppID: s.testApp.ID, OrgID: s.testOrg.ID, Name: "release"}
	require.NoError(s.T(), s.deps.DB.WithContext(s.ctx).Create(main).Error)
	require.NoError(s.T(), s.deps.DB.WithContext(s.ctx).Create(release).Error)
	s.connectInstallToBranch(onMain, main)
	s.connectInstallToBranch(onRelease, release)

	var resp []app.Install

	rr := s.makeRequest(http.MethodGet, "/v1/installs?branches=main", nil)
	require.Equal(s.T(), http.StatusOK, rr.Code)
	require.NoError(s.T(), json.Unmarshal(rr.Body.Bytes(), &resp))
	require.Len(s.T(), resp, 1)
	assert.Equal(s.T(), onMain.ID, resp[0].ID)

	rr = s.makeRequest(http.MethodGet, "/v1/installs?branches=main,release", nil)
	require.Equal(s.T(), http.StatusOK, rr.Code)
	require.NoError(s.T(), json.Unmarshal(rr.Body.Bytes(), &resp))
	assert.Len(s.T(), resp, 2)

	rr = s.makeRequest(http.MethodGet, "/v1/installs?branches=__none__", nil)
	require.Equal(s.T(), http.StatusOK, rr.Code)
	require.NoError(s.T(), json.Unmarshal(rr.Body.Bytes(), &resp))
	require.Len(s.T(), resp, 1)
	assert.Equal(s.T(), unconnected.ID, resp[0].ID)

	rr = s.makeRequest(http.MethodGet, "/v1/installs?branches=main,__none__", nil)
	require.Equal(s.T(), http.StatusOK, rr.Code)
	require.NoError(s.T(), json.Unmarshal(rr.Body.Bytes(), &resp))
	assert.Len(s.T(), resp, 2)

	rr = s.makeRequest(http.MethodGet, "/v1/installs", nil)
	require.Equal(s.T(), http.StatusOK, rr.Code)
	require.NoError(s.T(), json.Unmarshal(rr.Body.Bytes(), &resp))
	assert.Len(s.T(), resp, 3)
}

func (s *InstallsServiceTestSuite) TestGetOrgInstallsResolvesCloudPlatform() {
	for _, tc := range s.cloudPlatformResolutionTestCases() {
		s.Run(tc.name, func() {
			install := tc.setup()

			rr := s.makeRequest(http.MethodGet, "/v1/installs", nil)
			if rr.Code != http.StatusOK {
				s.T().Logf("Status: %d, Body: %s", rr.Code, rr.Body.String())
			}
			require.Equal(s.T(), http.StatusOK, rr.Code)

			var resp []app.Install
			require.NoError(s.T(), json.Unmarshal(rr.Body.Bytes(), &resp))

			found := findInstallByID(resp, install.ID)
			require.NotNil(s.T(), found, "install %s should be present in org installs list", install.ID)
			assert.Equal(s.T(), tc.expectedCloudPlatform, found.CloudPlatform)
			assert.Equal(s.T(), tc.expectedRunnerType, found.RunnerType)
		})
	}
}

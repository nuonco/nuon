package service

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/go-playground/validator/v10"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"
	"go.uber.org/fx"
	"go.uber.org/fx/fxtest"
	"go.uber.org/zap"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/pkg/shortid/domains"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/apisurface"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/runnerguard"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
	"github.com/nuonco/nuon/services/ctl-api/tests"
	"github.com/nuonco/nuon/services/ctl-api/tests/testseed"
)

type CreateTerraformWorkspaceTestService struct {
	fx.In
	DB             *gorm.DB `name:"psql"`
	CHDB           *gorm.DB `name:"ch"`
	V              *validator.Validate
	L              *zap.Logger
	Seeder         *testseed.Seeder
	RunnersService *service
}

type CreateTerraformWorkspaceTestSuite struct {
	tests.BaseDBTestSuite
	app     *fxtest.App
	service CreateTerraformWorkspaceTestService
	router  *gin.Engine
	testOrg *app.Org
	testAcc *app.Account
}

func TestCreateTerraformWorkspaceSuite(t *testing.T) {
	if os.Getenv("INTEGRATION") != "true" {
		t.Skip("INTEGRATION is not set, skipping")
		return
	}
	suite.Run(t, new(CreateTerraformWorkspaceTestSuite))
}

func (s *CreateTerraformWorkspaceTestSuite) SetupSuite() {
	s.BaseDBTestSuite.SetupSuite()
	gin.SetMode(gin.TestMode)

	options := append(
		tests.CtlApiFXOptions(s.T()),
		testDependencyOptions(),
		fx.Provide(New),
		fx.Populate(&s.service),
	)

	s.app = fxtest.New(s.T(), options...)
	s.app.RequireStart()
	s.SetDB(s.service.DB)
}

func (s *CreateTerraformWorkspaceTestSuite) SetupTest() {
	s.BaseDBTestSuite.SetupTest()
	s.setupTestData()

	// Create router with public routes (V2 endpoint needs org context)
	s.router = nativePublicTestRouter(s.T(), tests.RouterOptions{
		L:       s.service.L,
		DB:      s.service.DB,
		TestOrg: s.testOrg,
		TestAcc: s.testAcc,
	})
	err := s.service.RunnersService.RegisterPublicRoutes(s.router)
	require.NoError(s.T(), err)
}

func (s *CreateTerraformWorkspaceTestSuite) TearDownSuite() {
	s.app.RequireStop()
}

func (s *CreateTerraformWorkspaceTestSuite) setupTestData() {
	ctx := context.Background()

	ctx, s.testAcc = s.service.Seeder.EnsureAccount(ctx, s.T())
	s.testOrg = s.service.Seeder.CreateOrg(ctx, s.T())
}

func (s *CreateTerraformWorkspaceTestSuite) makeRequest(method, path string, body interface{}) *httptest.ResponseRecorder {
	var reqBody *bytes.Buffer
	if body != nil {
		jsonData, err := json.Marshal(body)
		require.NoError(s.T(), err)
		reqBody = bytes.NewBuffer(jsonData)
	} else {
		reqBody = bytes.NewBuffer([]byte{})
	}

	req, err := http.NewRequest(method, path, reqBody)
	require.NoError(s.T(), err)
	req.Header.Set("Content-Type", "application/json")

	rr := httptest.NewRecorder()
	s.router.ServeHTTP(rr, req)
	return rr
}

func (s *CreateTerraformWorkspaceTestSuite) TestCreateTerraformWorkspace() {
	ctx := cctx.SetAccountContext(context.Background(), s.testAcc)
	ctx = cctx.SetOrgContext(ctx, s.testOrg)
	a := s.service.Seeder.CreateApp(ctx, s.T())
	s.service.Seeder.CreateAppConfig(ctx, s.T(), a.ID)
	install := s.service.Seeder.CreateInstall(ctx, s.T(), a)
	testCases := []struct {
		name         string
		reqBody      interface{}
		expectedCode int
		validateFunc func(*app.TerraformWorkspace)
	}{
		{
			name: "successfully create workspace",
			reqBody: CreateTerraformWorkspaceRequest{
				OwnerID:   a.ID,
				OwnerType: "app",
			},
			expectedCode: http.StatusCreated,
			validateFunc: func(ws *app.TerraformWorkspace) {
				assert.NotEmpty(s.T(), ws.ID)
				assert.Equal(s.T(), s.testOrg.ID, ws.OrgID)
				assert.Equal(s.T(), s.testAcc.ID, ws.CreatedByID)
				assert.Equal(s.T(), "app", ws.OwnerType)

				// Verify in database
				var dbWS app.TerraformWorkspace
				err := s.service.DB.Where("id = ?", ws.ID).First(&dbWS).Error
				require.NoError(s.T(), err)
				assert.Equal(s.T(), ws.ID, dbWS.ID)

				s.T().Cleanup(func() {
					s.service.DB.Unscoped().Delete(&dbWS)
				})
			},
		},
		{
			name: "create workspace with org owner type",
			reqBody: CreateTerraformWorkspaceRequest{
				OwnerID:   s.testOrg.ID,
				OwnerType: "org",
			},
			expectedCode: http.StatusCreated,
			validateFunc: func(ws *app.TerraformWorkspace) {
				assert.Equal(s.T(), "org", ws.OwnerType)
				assert.Equal(s.T(), s.testOrg.ID, ws.OwnerID)

				s.T().Cleanup(func() {
					s.service.DB.Unscoped().Where("id = ?", ws.ID).Delete(&app.TerraformWorkspace{})
				})
			},
		},
		{
			name: "create workspace with install owner type",
			reqBody: CreateTerraformWorkspaceRequest{
				OwnerID:   install.ID,
				OwnerType: "install",
			},
			expectedCode: http.StatusCreated,
			validateFunc: func(ws *app.TerraformWorkspace) {
				assert.Equal(s.T(), "install", ws.OwnerType)

				s.T().Cleanup(func() {
					s.service.DB.Unscoped().Where("id = ?", ws.ID).Delete(&app.TerraformWorkspace{})
				})
			},
		},
		{
			name:         "missing owner_id returns 400",
			reqBody:      CreateTerraformWorkspaceRequest{OwnerType: "app"},
			expectedCode: http.StatusBadRequest,
		},
		{
			name:         "missing owner_type returns 400",
			reqBody:      CreateTerraformWorkspaceRequest{OwnerID: domains.NewAppID()},
			expectedCode: http.StatusBadRequest,
		},
		{
			name:         "empty request body returns 400",
			reqBody:      CreateTerraformWorkspaceRequest{},
			expectedCode: http.StatusBadRequest,
		},
		{
			name:         "invalid JSON returns 400",
			reqBody:      "invalid json",
			expectedCode: http.StatusBadRequest,
		},
	}

	for _, tc := range testCases {
		s.Run(tc.name, func() {
			rr := s.makeRequest("POST", "/v1/terraform-workspaces", tc.reqBody)

			if rr.Code != tc.expectedCode {
				s.T().Logf("Status: %d, Body: %s", rr.Code, rr.Body.String())
			}
			require.Equal(s.T(), tc.expectedCode, rr.Code)

			if tc.validateFunc != nil && rr.Code == http.StatusCreated {
				var workspace app.TerraformWorkspace
				err := json.Unmarshal(rr.Body.Bytes(), &workspace)
				require.NoError(s.T(), err)
				tc.validateFunc(&workspace)
			}
		})
	}
}

func (s *CreateTerraformWorkspaceTestSuite) TestNativeWorkspaceOwnerBoundary() {
	for listener, runnerListener := range map[string]bool{"public": false, "runner": true} {
		for principalName, principalType := range map[string]struct{ workload, job bool }{
			"runner": {workload: true}, "job": {workload: true, job: true}, "org admin": {},
		} {
			s.Run(listener+"/"+principalName, func() {
				t := s.T()
				ctx := cctx.SetAccountContext(context.Background(), s.testAcc)
				org := s.service.Seeder.CreateOrg(ctx, t)
				ctx = cctx.SetOrgContext(ctx, org)
				db := s.service.DB.WithContext(ctx)
				a := s.service.Seeder.CreateApp(ctx, t)
				config := s.service.Seeder.CreateAppConfig(ctx, t, a.ID)
				install := s.service.Seeder.CreateInstall(ctx, t, a)
				otherInstall := s.service.Seeder.CreateInstall(ctx, t, a)
				component := s.service.Seeder.CreateComponent(ctx, t, a.ID, app.ComponentTypeTerraformModule)
				installed := s.service.Seeder.CreateInstallComponent(ctx, t, install.ID, component.ID)
				otherComponent := s.service.Seeder.CreateInstallComponent(ctx, t, otherInstall.ID, component.ID)
				connection := s.service.Seeder.CreateTerraformComponentConfigConnection(ctx, t, component.ID, config.ID)
				build := s.service.Seeder.CreateComponentBuild(ctx, t, connection.ID)
				deploy := s.service.Seeder.CreateInstallDeploy(ctx, t, installed.ID, build.ID)
				sandboxRun := &app.InstallSandboxRun{InstallID: install.ID, AppSandboxConfigID: install.AppSandboxConfigID}
				require.NoError(t, db.Create(sandboxRun).Error)
				actionRun := &app.InstallActionWorkflowRun{InstallID: install.ID}
				require.NoError(t, db.Create(actionRun).Error)
				workflow := s.service.Seeder.CreateWorkflow(ctx, t, install.ID, app.WorkflowTypeProvision)
				step := s.service.Seeder.CreateWorkflowStep(ctx, t, workflow.ID)
				notebook := &app.Notebook{InstallID: install.ID, Name: "acme"}
				require.NoError(t, db.Create(notebook).Error)
				job := s.service.Seeder.CreateRunnerJob(ctx, t, installed.ID, "install_components")
				var runner app.Runner
				require.NoError(t, db.Where(app.Runner{ID: job.RunnerID}).Take(&runner).Error)
				require.NoError(t, db.Model(&app.RunnerGroup{}).Where(app.RunnerGroup{ID: runner.RunnerGroupID}).Updates(app.RunnerGroup{
					Type: app.RunnerGroupTypeInstall, OwnerType: "installs", OwnerID: install.ID,
				}).Error)
				process := &app.RunnerProcess{RunnerID: runner.ID, Type: app.RunnerProcessTypeInstall}
				require.NoError(t, db.Create(process).Error)
				foreignOrg := s.service.Seeder.CreateOrg(ctx, t)
				listed := map[string]bool{}

				principal := s.testAcc
				if principalType.workload {
					subject := runner.ID
					if principalType.job {
						subject = job.ID
					}
					principal = s.service.Seeder.CreateServiceAccount(ctx, t, subject)
					role := app.RoleDefinition{OrgID: org.ID, Title: "Acme workspace state",
						Permissions: []permissions.PermissionRef{permissions.TerraformCreate.Ref(), permissions.TerraformRead.Ref(),
							permissions.TerraformLock.Ref(), permissions.TerraformStateWrite.Ref()},
						Scopes: []permissions.ResourceKind{permissions.KindInstall}}
					require.NoError(t, db.Create(&role).Error)
					for _, installID := range []string{install.ID, otherInstall.ID} {
						require.NoError(t, db.Create(&app.RoleBinding{OrgID: org.ID, PrincipalType: app.BindingPrincipalAccount,
							PrincipalID: principal.ID, RoleID: role.ID, ScopeKind: permissions.KindInstall,
							ScopeID: installID, Source: app.BindingSourceCustomer}).Error)
					}
				}
				opts := tests.RouterOptions{L: s.service.L, DB: s.service.DB, TestOrg: org, TestAcc: principal,
					NativeAuth: true, CredentialOrgListener: runnerListener}
				if principalType.workload {
					s.router = tests.NewTestRouter(opts)
				} else {
					s.router = nativePublicTestRouter(t, opts)
				}
				api := permissions.APICtl
				if runnerListener {
					api = permissions.APIRunner
				}
				s.router.Use(apisurface.New(apisurface.Params{}).Handler(api))
				if runnerListener {
					guard := runnerguard.New(runnerguard.Params{DB: s.service.DB})
					s.router.Use(guard.JobHandler(), guard.InstallHandler())
					require.NoError(t, s.service.RunnersService.RegisterRunnerRoutes(s.router))
				} else {
					require.NoError(t, s.service.RunnersService.RegisterPublicRoutes(s.router))
				}

				for name, tc := range map[string]struct {
					ownerType, ownerID, workspaceID string
					workloadAllowed, foreignOrg     bool
				}{
					"install alias":       {ownerType: "install", ownerID: install.ID, workloadAllowed: true},
					"installs":            {ownerType: "installs", ownerID: install.ID, workloadAllowed: true},
					"component":           {ownerType: "install_components", ownerID: installed.ID, workloadAllowed: true},
					"sandbox":             {ownerType: "install_sandboxes", ownerID: install.InstallSandbox.ID, workspaceID: install.InstallSandbox.TerraformWorkspace.ID, workloadAllowed: true},
					"sandbox run":         {ownerType: "install_sandbox_runs", ownerID: sandboxRun.ID, workloadAllowed: true},
					"action run":          {ownerType: "install_action_workflow_runs", ownerID: actionRun.ID, workloadAllowed: true},
					"deploy":              {ownerType: "install_deploys", ownerID: deploy.ID, workloadAllowed: true},
					"workflow step":       {ownerType: "install_workflow_steps", ownerID: step.ID, workloadAllowed: true},
					"runner":              {ownerType: "runners", ownerID: runner.ID},
					"runner alias":        {ownerType: "runner_operations", ownerID: runner.ID},
					"runner process":      {ownerType: "runner_processes", ownerID: process.ID},
					"notebook":            {ownerType: "notebooks", ownerID: notebook.ID},
					"direct workflow":     {ownerType: "install_workflows", ownerID: workflow.ID},
					"org":                 {ownerType: "org", ownerID: org.ID},
					"org alias":           {ownerType: "orgs", ownerID: org.ID},
					"app":                 {ownerType: "app", ownerID: a.ID},
					"app alias":           {ownerType: "apps", ownerID: a.ID},
					"app component":       {ownerType: "component", ownerID: component.ID},
					"app component alias": {ownerType: "components", ownerID: component.ID},
					"other install":       {ownerType: "installs", ownerID: otherInstall.ID},
					"other component":     {ownerType: "install_components", ownerID: otherComponent.ID},
					"foreign org":         {ownerType: "org", ownerID: foreignOrg.ID, foreignOrg: true},
				} {
					s.Run(name, func() {
						t := s.T()
						allowed := !tc.foreignOrg && (!principalType.workload || tc.workloadAllowed)
						workspace := app.TerraformWorkspace{ID: tc.workspaceID, OwnerType: tc.ownerType, OwnerID: tc.ownerID}
						if workspace.ID == "" {
							rr := s.makeRequest(http.MethodPost, "/v1/terraform-workspaces", CreateTerraformWorkspaceRequest{OwnerID: tc.ownerID, OwnerType: tc.ownerType})
							expected := http.StatusNotFound
							if allowed {
								expected = http.StatusCreated
							}
							require.Equal(t, expected, rr.Code, "Status: %d, Body: %s", rr.Code, rr.Body.String())
							var count int64
							require.NoError(t, db.Model(&app.TerraformWorkspace{}).Where(app.TerraformWorkspace{OwnerID: tc.ownerID, OwnerType: tc.ownerType}).Count(&count).Error)
							if allowed {
								require.EqualValues(t, 1, count)
								require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &workspace))
							} else {
								require.Zero(t, count)
								seedCtx := ctx
								if tc.foreignOrg {
									seedCtx = cctx.SetOrgContext(seedCtx, foreignOrg)
								}
								require.NoError(t, s.service.DB.WithContext(seedCtx).Create(&workspace).Error)
							}
						}
						expected := http.StatusNotFound
						if allowed {
							expected = http.StatusOK
						}
						for _, request := range []struct {
							method, path string
							body         any
						}{
							{http.MethodGet, "/v1/terraform-workspaces/" + workspace.ID, nil},
							{http.MethodPost, "/v1/terraform-workspaces/" + workspace.ID + "/lock", app.TerraformLock{ID: workspace.ID, Operation: "apply"}},
							{http.MethodPost, "/v1/terraform-backend?workspace_id=" + workspace.ID, app.TerraformStateData{Version: 4, Serial: 1, TerraformVersion: "1.9.0"}},
						} {
							rr := s.makeRequest(request.method, request.path, request.body)
							require.Equal(t, expected, rr.Code, "%s %s: Status: %d, Body: %s", request.method, request.path, rr.Code, rr.Body.String())
						}
						var locks, states int64
						require.NoError(t, db.Model(&app.TerraformWorkspaceLock{}).Where(app.TerraformWorkspaceLock{WorkspaceID: workspace.ID}).Count(&locks).Error)
						require.NoError(t, db.Model(&app.TerraformWorkspaceState{}).Where(app.TerraformWorkspaceState{TerraformWorkspaceID: workspace.ID}).Count(&states).Error)
						if allowed {
							require.EqualValues(t, 1, locks)
							require.EqualValues(t, 1, states)
						} else {
							require.Zero(t, locks)
							require.Zero(t, states)
						}
						if !tc.foreignOrg {
							listed[workspace.ID] = allowed
						}
					})
				}
				rr := s.makeRequest(http.MethodGet, "/v1/terraform-workspaces", nil)
				require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
				var workspaces []app.TerraformWorkspace
				require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &workspaces))
				got := map[string]bool{}
				for _, workspace := range workspaces {
					got[workspace.ID] = true
				}
				for id, allowed := range listed {
					require.Equal(t, allowed, got[id], "workspace %s", id)
				}
			})
		}
	}
}

package service

import (
	"context"
	"encoding/json"
	"fmt"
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
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/account"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/roles"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
	"github.com/nuonco/nuon/services/ctl-api/tests"
	"github.com/nuonco/nuon/services/ctl-api/tests/testseed"
)

type GetRunnerCtlAPITestService struct {
	fx.In
	DB             *gorm.DB `name:"psql"`
	CHDB           *gorm.DB `name:"ch"`
	V              *validator.Validate
	L              *zap.Logger
	Seeder         *testseed.Seeder
	RunnersService *service
}

type GetRunnerCtlAPITestSuite struct {
	tests.BaseDBTestSuite
	app                   *fxtest.App
	service               GetRunnerCtlAPITestService
	router                *gin.Engine
	testOrg               *app.Org
	testAcc               *app.Account
	testRunner            *app.Runner
	testRunnerGrp         *app.RunnerGroup
	testRunnerGrpSettings *app.RunnerGroupSettings
}

func TestGetRunnerCtlAPISuite(t *testing.T) {
	if os.Getenv("INTEGRATION") != "true" {
		t.Skip("INTEGRATION is not set, skipping")
		return
	}
	suite.Run(t, new(GetRunnerCtlAPITestSuite))
}

func (s *GetRunnerCtlAPITestSuite) SetupSuite() {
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

func (s *GetRunnerCtlAPITestSuite) SetupTest() {
	s.BaseDBTestSuite.SetupTest()
	s.setupTestData()

	// Create router with public routes
	s.router = nativePublicTestRouter(s.T(), tests.RouterOptions{
		L:       s.service.L,
		DB:      s.service.DB,
		TestOrg: s.testOrg,
		TestAcc: s.testAcc,
	})
	err := s.service.RunnersService.RegisterPublicRoutes(s.router)
	require.NoError(s.T(), err)
}

func (s *GetRunnerCtlAPITestSuite) TearDownSuite() {
	s.app.RequireStop()
}

func (s *GetRunnerCtlAPITestSuite) setupTestData() {
	ctx := context.Background()

	ctx, s.testAcc = s.service.Seeder.EnsureAccount(ctx, s.T())
	s.testOrg = s.service.Seeder.CreateOrg(ctx, s.T())

	// Create runner group
	s.testRunnerGrp = &app.RunnerGroup{
		ID:        domains.NewRunnerGroupID(),
		OrgID:     s.testOrg.ID,
		OwnerID:   s.testOrg.ID,
		OwnerType: "org",
		Type:      app.RunnerGroupTypeOrg,
		Platform:  app.AppRunnerTypeAWSEKS,
	}
	err := s.service.DB.WithContext(ctx).Create(s.testRunnerGrp).Error
	require.NoError(s.T(), err)

	// Create runner group settings (required for Preload test)
	s.testRunnerGrpSettings = &app.RunnerGroupSettings{
		ID:                domains.NewRunnerGroupSettingsID(),
		OrgID:             s.testOrg.ID,
		RunnerGroupID:     s.testRunnerGrp.ID,
		ContainerImageURL: "test.ecr.aws/runner",
		ContainerImageTag: "v1.0.0",
		RunnerAPIURL:      "https://runner-api.test.com",
		SandboxMode:       true,
	}
	err = s.service.DB.WithContext(ctx).Create(s.testRunnerGrpSettings).Error
	require.NoError(s.T(), err)

	// Create runner
	s.testRunner = &app.Runner{
		ID:            domains.NewRunnerID(),
		OrgID:         s.testOrg.ID,
		Name:          "test-runner",
		DisplayName:   "Test Runner",
		Status:        app.RunnerStatusActive,
		RunnerGroupID: s.testRunnerGrp.ID,
	}
	err = s.service.DB.WithContext(ctx).Create(s.testRunner).Error
	require.NoError(s.T(), err)
}

func (s *GetRunnerCtlAPITestSuite) makeRequest(method, path string) *httptest.ResponseRecorder {
	req, err := http.NewRequest(method, path, nil)
	require.NoError(s.T(), err)

	rr := httptest.NewRecorder()
	s.router.ServeHTTP(rr, req)
	return rr
}

func (s *GetRunnerCtlAPITestSuite) TestJobRunnerBindingReads() {
	t := s.T()
	ctx := cctx.SetOrgContext(cctx.SetAccountContext(context.Background(), s.testAcc), s.testOrg)
	db := s.service.DB.WithContext(ctx)
	require.NoError(t, db.Model(s.testRunnerGrp).Update("owner_type", "orgs").Error)
	other := &app.Runner{ID: domains.NewRunnerID(), OrgID: s.testOrg.ID, Name: "other-runner",
		DisplayName: "Other runner", RunnerGroupID: s.testRunnerGrp.ID, Status: app.RunnerStatusActive}
	require.NoError(t, db.Create(other).Error)
	stream := &app.LogStream{OrgID: s.testOrg.ID, OwnerID: s.testRunner.ID, OwnerType: "runners"}
	require.NoError(t, db.Create(stream).Error)
	job := &app.RunnerJob{OrgID: s.testOrg.ID, RunnerID: s.testRunner.ID, LogStreamID: &stream.ID, Status: app.RunnerJobStatusAvailable,
		Type: app.RunnerJobTypeTerraformDeploy, Group: app.RunnerJobGroupDeploy, Operation: app.RunnerJobOperationTypeApplyPlan, MaxExecutions: 1}
	client := authz.New(authz.Params{DB: s.service.DB})
	accounts := account.New(account.Params{DB: s.service.DB, AuthzClient: client})
	require.NoError(t, accounts.CreateRunnerJob(ctx, job))
	managed, err := accounts.EnsureRunnerJob(ctx, job.ID)
	require.NoError(t, err)
	var principal app.Account
	require.NoError(t, db.Where(app.Account{ID: managed.AccountID}).Take(&principal).Error)
	role, err := client.StandardRole(ctx, s.testOrg.ID, roles.RunnerJob)
	require.NoError(t, err)
	var jobBinding app.RoleBinding
	require.NoError(t, db.Where(app.RoleBinding{PrincipalID: principal.ID, RoleID: role.ID}).Take(&jobBinding).Error)
	runnerRole, err := client.StandardRole(ctx, s.testOrg.ID, roles.JobRunner)
	require.NoError(t, err)
	var runnerBinding app.RoleBinding
	require.NoError(t, db.Where(app.RoleBinding{PrincipalID: principal.ID, RoleID: runnerRole.ID}).Take(&runnerBinding).Error)
	router := tests.NewTestRouter(tests.RouterOptions{L: s.service.L, DB: s.service.DB, TestOrg: s.testOrg,
		TestAcc: &principal, NativeAuth: true, CredentialOrgListener: true})
	require.NoError(t, s.service.RunnersService.RegisterRunnerRoutes(router))
	check := func(runnerID, suffix string, status int) {
		t.Helper()
		rr := httptest.NewRecorder()
		router.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/v1/runners/"+runnerID+suffix, nil))
		require.Equal(t, status, rr.Code, "%s: %s", suffix, rr.Body.String())
	}
	for _, suffix := range []string{"", "/settings", "/sandbox-configs"} {
		check(s.testRunner.ID, suffix, http.StatusOK)
		check(other.ID, suffix, http.StatusNotFound)
	}
	check(s.testRunner.ID, "/jobs", http.StatusNotFound)
	require.NoError(t, db.Delete(&jobBinding).Error)
	check(s.testRunner.ID, "/settings", http.StatusOK)
	require.NoError(t, db.Model(job).Update("runner_id", other.ID).Error)
	check(s.testRunner.ID, "/settings", http.StatusOK)
	check(other.ID, "/settings", http.StatusNotFound)
	require.NoError(t, db.Delete(s.testRunner).Error)
	check(s.testRunner.ID, "/settings", http.StatusNotFound)
	require.NoError(t, db.Unscoped().Model(s.testRunner).UpdateColumn("deleted_at", 0).Error)
	check(s.testRunner.ID, "/settings", http.StatusOK)
	require.NoError(t, db.Delete(&runnerBinding).Error)
	check(s.testRunner.ID, "/settings", http.StatusNotFound)
	custom := app.RoleDefinition{OrgID: s.testOrg.ID, Title: "Acme job runner reader",
		Permissions: []permissions.PermissionRef{permissions.RunnerInspect.Ref()}, Scopes: []permissions.ResourceKind{permissions.KindRunner}}
	require.NoError(t, db.Create(&custom).Error)
	runnerBinding.ID, runnerBinding.DeletedAt, runnerBinding.RoleID, runnerBinding.Source, runnerBinding.ScopeID = "", 0, custom.ID, app.BindingSourceCustomer, other.ID
	require.NoError(t, db.Create(&runnerBinding).Error)
	check(other.ID, "/settings", http.StatusOK)
	check(s.testRunner.ID, "/settings", http.StatusNotFound)
	check(other.ID, "/sandbox-configs", http.StatusNotFound)
	require.NoError(t, accounts.DeleteRunnerJobCredentials(ctx, job.ID))
	var live int64
	require.NoError(t, db.Model(&app.RoleBinding{}).Where(app.RoleBinding{PrincipalID: principal.ID}).Count(&live).Error)
	require.Zero(t, live)
}

func (s *GetRunnerCtlAPITestSuite) TestGetRunnerCtlAPI() {
	testCases := []struct {
		name             string
		setupFunc        func() string
		expectedCode     int
		validateFunc     func(*app.Runner)
		expectedNotFound bool
	}{
		{
			name: "successfully get runner with preloaded associations",
			setupFunc: func() string {
				// Use the existing test runner
				return s.testRunner.ID
			},
			expectedCode: http.StatusOK,
			validateFunc: func(runner *app.Runner) {
				assert.Equal(s.T(), s.testOrg.ID, runner.OrgID)
				assert.Equal(s.T(), s.testRunnerGrp.ID, runner.RunnerGroupID)
				assert.Equal(s.T(), "test-runner", runner.Name)
				assert.Equal(s.T(), "Test Runner", runner.DisplayName)
				assert.Equal(s.T(), app.RunnerStatusActive, runner.Status)

				// Verify RunnerGroup is populated (json:"runner_group,omitzero")
				assert.Equal(s.T(), s.testRunnerGrp.ID, runner.RunnerGroup.ID)

				// Verify RunnerGroup.Settings is populated
				assert.Equal(s.T(), s.testRunnerGrpSettings.ID, runner.RunnerGroup.Settings.ID)
				assert.Equal(s.T(), "test.ecr.aws/runner", runner.RunnerGroup.Settings.ContainerImageURL)
				assert.Equal(s.T(), "v1.0.0", runner.RunnerGroup.Settings.ContainerImageTag)
			},
		},
		{
			name: "runner not found returns error",
			setupFunc: func() string {
				return "rnnnonexistent123456789012"
			},
			expectedCode:     http.StatusNotFound,
			expectedNotFound: true,
		},
		{
			name: "runner in different org not accessible",
			setupFunc: func() string {
				ctx := context.Background()
				ctx = cctx.SetAccountContext(ctx, s.testAcc)

				// Create second org
				org2ID := domains.NewOrgID()
				org2 := &app.Org{
					ID:          org2ID,
					Name:        fmt.Sprintf("other-org-%s", org2ID),
					SandboxMode: true,
					NotificationsConfig: app.NotificationsConfig{
						InternalSlackWebhookURL: "https://hooks.slack.com/bar",
					},
				}
				err := s.service.DB.WithContext(ctx).Create(org2).Error
				require.NoError(s.T(), err)

				// Create runner group for org2
				runnerGrp2 := &app.RunnerGroup{
					ID:        domains.NewRunnerGroupID(),
					OrgID:     org2.ID,
					OwnerID:   org2.ID,
					OwnerType: "org",
					Type:      app.RunnerGroupTypeOrg,
					Platform:  app.AppRunnerTypeAWSEKS,
				}
				err = s.service.DB.WithContext(ctx).Create(runnerGrp2).Error
				require.NoError(s.T(), err)

				// Create runner in org2
				runner2 := &app.Runner{
					ID:            domains.NewRunnerID(),
					OrgID:         org2.ID,
					Name:          "runner-org2",
					DisplayName:   "Runner in Org 2",
					Status:        app.RunnerStatusActive,
					RunnerGroupID: runnerGrp2.ID,
				}
				err = s.service.DB.WithContext(ctx).Create(runner2).Error
				require.NoError(s.T(), err)

				s.T().Cleanup(func() {
					s.service.DB.Unscoped().Delete(runner2)
					s.service.DB.Unscoped().Delete(runnerGrp2)
					s.service.DB.Unscoped().Delete(org2)
				})

				return runner2.ID
			},
			expectedCode:     http.StatusNotFound,
			expectedNotFound: true,
		},
		{
			name: "multiple runners exist, correct one returned by ID",
			setupFunc: func() string {
				ctx := context.Background()
				ctx = cctx.SetAccountContext(ctx, s.testAcc)

				// Create additional runners in same org
				runner2 := &app.Runner{
					ID:            domains.NewRunnerID(),
					OrgID:         s.testOrg.ID,
					Name:          "test-runner-2",
					DisplayName:   "Test Runner 2",
					Status:        app.RunnerStatusActive,
					RunnerGroupID: s.testRunnerGrp.ID,
				}
				err := s.service.DB.WithContext(ctx).Create(runner2).Error
				require.NoError(s.T(), err)

				runner3 := &app.Runner{
					ID:            domains.NewRunnerID(),
					OrgID:         s.testOrg.ID,
					Name:          "test-runner-3",
					DisplayName:   "Test Runner 3",
					Status:        app.RunnerStatusPending,
					RunnerGroupID: s.testRunnerGrp.ID,
				}
				err = s.service.DB.WithContext(ctx).Create(runner3).Error
				require.NoError(s.T(), err)

				s.T().Cleanup(func() {
					s.service.DB.Unscoped().Delete(runner2)
					s.service.DB.Unscoped().Delete(runner3)
				})

				// Return runner2's ID for verification
				return runner2.ID
			},
			expectedCode: http.StatusOK,
			validateFunc: func(runner *app.Runner) {
				assert.Equal(s.T(), "test-runner-2", runner.Name)
				assert.Equal(s.T(), "Test Runner 2", runner.DisplayName)
				assert.Equal(s.T(), app.RunnerStatusActive, runner.Status)
			},
		},
		{
			name: "runner with different status values",
			setupFunc: func() string {
				ctx := context.Background()
				ctx = cctx.SetAccountContext(ctx, s.testAcc)

				runner := &app.Runner{
					ID:            domains.NewRunnerID(),
					OrgID:         s.testOrg.ID,
					Name:          "pending-runner",
					DisplayName:   "Pending Runner",
					Status:        app.RunnerStatusPending,
					RunnerGroupID: s.testRunnerGrp.ID,
				}
				err := s.service.DB.WithContext(ctx).Create(runner).Error
				require.NoError(s.T(), err)

				s.T().Cleanup(func() {
					s.service.DB.Unscoped().Delete(runner)
				})

				return runner.ID
			},
			expectedCode: http.StatusOK,
			validateFunc: func(runner *app.Runner) {
				assert.Equal(s.T(), app.RunnerStatusPending, runner.Status)
				assert.Equal(s.T(), "pending-runner", runner.Name)
			},
		},
	}

	for _, tc := range testCases {
		s.Run(tc.name, func() {
			runnerID := tc.setupFunc()
			rr := s.makeRequest("GET", "/v1/runners/"+runnerID)

			if rr.Code != tc.expectedCode {
				s.T().Logf("Status: %d, Body: %s", rr.Code, rr.Body.String())
			}
			require.Equal(s.T(), tc.expectedCode, rr.Code)

			if tc.expectedNotFound {
				assert.Contains(s.T(), rr.Body.String(), "error")
			} else if tc.validateFunc != nil {
				var runner app.Runner
				err := json.Unmarshal(rr.Body.Bytes(), &runner)
				require.NoError(s.T(), err)
				tc.validateFunc(&runner)
			}
		})
	}
}

func (s *GetRunnerCtlAPITestSuite) TestGetRunnerCtlAPIWithDifferentStatuses() {
	statuses := []struct {
		status      app.RunnerStatus
		name        string
		displayName string
	}{
		{app.RunnerStatusActive, "active-runner", "Active Runner"},
		{app.RunnerStatusPending, "pending-runner", "Pending Runner"},
		{app.RunnerStatusError, "error-runner", "Error Runner"},
		{app.RunnerStatusDeprovisioning, "deprovisioning-runner", "Deprovisioning Runner"},
	}

	for _, tc := range statuses {
		s.Run(string(tc.status), func() {
			ctx := context.Background()
			ctx = cctx.SetAccountContext(ctx, s.testAcc)

			runner := &app.Runner{
				ID:            domains.NewRunnerID(),
				OrgID:         s.testOrg.ID,
				Name:          tc.name,
				DisplayName:   tc.displayName,
				Status:        tc.status,
				RunnerGroupID: s.testRunnerGrp.ID,
			}
			err := s.service.DB.WithContext(ctx).Create(runner).Error
			require.NoError(s.T(), err)

			rr := s.makeRequest("GET", "/v1/runners/"+runner.ID)

			if rr.Code != http.StatusOK {
				s.T().Logf("Status: %d, Body: %s", rr.Code, rr.Body.String())
			}
			require.Equal(s.T(), http.StatusOK, rr.Code)

			var result app.Runner
			err = json.Unmarshal(rr.Body.Bytes(), &result)
			require.NoError(s.T(), err)
			assert.Equal(s.T(), tc.status, result.Status)
			assert.Equal(s.T(), tc.name, result.Name)

			s.service.DB.Unscoped().Delete(runner)
		})
	}
}

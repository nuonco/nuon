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

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	actionshelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/actions/helpers"
	comphelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/components/helpers"
	installhelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/installs/helpers"
	vcshelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/vcs/helpers"
	"github.com/nuonco/nuon/services/ctl-api/tests"
	"github.com/nuonco/nuon/services/ctl-api/tests/testseed"
)

// CreateAppActionDeprecatedTestService holds all fx-injected dependencies for create app action tests.
type CreateAppActionDeprecatedTestService struct {
	fx.In

	DB             *gorm.DB `name:"psql"`
	CHDB           *gorm.DB `name:"ch"`
	V              *validator.Validate
	L              *zap.Logger
	VcsHelpers     *vcshelpers.Helpers
	CompHelpers    *comphelpers.Helpers
	ActionsHelpers *actionshelpers.Helpers
	InstallHelpers *installhelpers.Helpers
	ActionsService *service
	Seeder         *testseed.Seeder
}

// CreateAppActionDeprecatedTestSuite is the testify suite for CreateAppAction endpoint.
type CreateAppActionDeprecatedTestSuite struct {
	tests.BaseDBTestSuite

	app     *fxtest.App
	service CreateAppActionDeprecatedTestService
	router  *gin.Engine
	ctx     context.Context
	testOrg *app.Org
	testAcc *app.Account
	testApp *app.App
}

func TestCreateAppActionDeprecatedSuite(t *testing.T) {
	if os.Getenv("INTEGRATION") != "true" {
		t.Skip("INTEGRATION is not set, skipping")
		return
	}

	suite.Run(t, new(CreateAppActionDeprecatedTestSuite))
}

func (s *CreateAppActionDeprecatedTestSuite) SetupSuite() {
	s.BaseDBTestSuite.SetupSuite()
	gin.SetMode(gin.TestMode)

	options := append(
		tests.CtlApiFXOptionsWithMocks(tests.TestOpts{
			T: s.T(),

			CustomValidator: true,
		}),
		// service under test
		fx.Provide(New),
		fx.Populate(&s.service),
	)

	s.app = fxtest.New(s.T(), options...)
	s.app.RequireStart()

	// Store DB reference for automatic truncation
	s.SetDB(s.service.DB)
}

func (s *CreateAppActionDeprecatedTestSuite) SetupTest() {
	s.BaseDBTestSuite.SetupTest()
	s.setupTestData()

	// Reset mock before each test

	// Create test router with standard middlewares using helper
	seedActionAdmin(s.ctx, s.T(), s.service.DB, s.testOrg.ID, s.testAcc.ID)
	s.router = tests.NewTestRouter(tests.RouterOptions{
		NativeAuth: true,
		L:          s.service.L,
		DB:         s.service.DB,
		TestOrg:    s.testOrg,
		TestAcc:    s.testAcc,
	})

	err := s.service.ActionsService.RegisterPublicRoutes(s.router)
	require.NoError(s.T(), err)
}

func (s *CreateAppActionDeprecatedTestSuite) TearDownSuite() {
	s.app.RequireStop()
}

func (s *CreateAppActionDeprecatedTestSuite) setupTestData() {
	s.ctx = context.Background()
	s.ctx, s.testAcc = s.service.Seeder.EnsureAccount(s.ctx, s.T())
	s.ctx, s.testOrg = s.service.Seeder.EnsureOrg(s.ctx, s.T())
	s.testApp = s.service.Seeder.CreateApp(s.ctx, s.T())
}

func (s *CreateAppActionDeprecatedTestSuite) makeRequest(method, path string, body interface{}) *httptest.ResponseRecorder {
	var reqBody *bytes.Buffer
	if body != nil {
		jsonBytes, err := json.Marshal(body)
		require.NoError(s.T(), err)
		reqBody = bytes.NewBuffer(jsonBytes)
	} else {
		reqBody = bytes.NewBuffer(nil)
	}

	req, err := http.NewRequest(method, path, reqBody)
	require.NoError(s.T(), err)
	req.Header.Set("Content-Type", "application/json")

	rr := httptest.NewRecorder()
	s.router.ServeHTTP(rr, req)
	return rr
}

func (s *CreateAppActionDeprecatedTestSuite) TestCreateAppActionSuccess() {
	testCases := []struct {
		name         string
		actionName   string
		expectedCode int
		validateFunc func(*app.ActionWorkflow)
	}{
		{
			name:         "create action with valid name returns 201",
			actionName:   "test-action",
			expectedCode: http.StatusCreated,
			validateFunc: func(action *app.ActionWorkflow) {
				assert.Equal(s.T(), "test-action", action.Name)
				assert.Equal(s.T(), s.testOrg.ID, action.OrgID)
				assert.Equal(s.T(), s.testApp.ID, action.AppID)
				assert.Equal(s.T(), app.ActionWorkflowStatusActive, action.Status)
			},
		},
		{
			name:         "create action with different name returns 201",
			actionName:   "deploy-action",
			expectedCode: http.StatusCreated,
			validateFunc: func(action *app.ActionWorkflow) {
				assert.Equal(s.T(), "deploy-action", action.Name)
				assert.Equal(s.T(), s.testApp.ID, action.AppID)
			},
		},
	}

	for _, tc := range testCases {
		s.Run(tc.name, func() {
			// Reset mock before each subtest

			req := CreateAppActionRequest{
				Name: tc.actionName,
			}
			rr := s.makeRequest(http.MethodPost, "/v1/apps/"+s.testApp.ID+"/actions", req)

			if rr.Code != tc.expectedCode {
				s.T().Logf("Status: %d, Body: %s", rr.Code, rr.Body.String())
			}
			require.Equal(s.T(), tc.expectedCode, rr.Code)

			var response app.ActionWorkflow
			err := json.Unmarshal(rr.Body.Bytes(), &response)
			require.NoError(s.T(), err)

			if tc.validateFunc != nil {
				tc.validateFunc(&response)
			}

			// Verify action was created in database
			var dbAction app.ActionWorkflow
			err = s.service.DB.First(&dbAction, "id = ?", response.ID).Error
			require.NoError(s.T(), err)
			assert.Equal(s.T(), tc.actionName, dbAction.Name)
			assert.Equal(s.T(), s.testOrg.ID, dbAction.OrgID)
			assert.Equal(s.T(), s.testApp.ID, dbAction.AppID)
		})
	}
}

func (s *CreateAppActionDeprecatedTestSuite) TestCreateAppActionNonExistentApp() {
	req := CreateAppActionRequest{
		Name: "test-action",
	}
	rr := s.makeRequest(http.MethodPost, "/v1/apps/non-existent-app/actions", req)

	if rr.Code != http.StatusNotFound {
		s.T().Logf("Status: %d, Body: %s", rr.Code, rr.Body.String())
	}
	require.Equal(s.T(), http.StatusNotFound, rr.Code)
}

func (s *CreateAppActionDeprecatedTestSuite) TestCreateAppActionInvalidRequest() {
	testCases := []struct {
		name         string
		requestBody  interface{}
		expectedCode int
	}{
		{
			name:         "malformed JSON returns 400",
			requestBody:  "invalid json",
			expectedCode: http.StatusBadRequest,
		},
	}

	for _, tc := range testCases {
		s.Run(tc.name, func() {
			var reqBody *bytes.Buffer
			if str, ok := tc.requestBody.(string); ok {
				reqBody = bytes.NewBufferString(str)
			} else {
				jsonBytes, err := json.Marshal(tc.requestBody)
				require.NoError(s.T(), err)
				reqBody = bytes.NewBuffer(jsonBytes)
			}

			req, err := http.NewRequest(http.MethodPost, "/v1/apps/"+s.testApp.ID+"/actions", reqBody)
			require.NoError(s.T(), err)
			req.Header.Set("Content-Type", "application/json")

			rr := httptest.NewRecorder()
			s.router.ServeHTTP(rr, req)

			if rr.Code != tc.expectedCode {
				s.T().Logf("Status: %d, Body: %s", rr.Code, rr.Body.String())
			}
			require.Equal(s.T(), tc.expectedCode, rr.Code)
		})
	}
}

func (s *CreateAppActionDeprecatedTestSuite) TestCreateAppActionDifferentOrg() {
	// Create app in different org
	ctx2 := context.Background()
	ctx2, _ = s.service.Seeder.EnsureAccount(ctx2, s.T())
	ctx2, _ = s.service.Seeder.EnsureOrg(ctx2, s.T())
	otherApp := s.service.Seeder.CreateApp(ctx2, s.T())

	req := CreateAppActionRequest{
		Name: "test-action",
	}

	rr := s.makeRequest(http.MethodPost, "/v1/apps/"+otherApp.ID+"/actions", req)

	require.Equal(s.T(), http.StatusNotFound, rr.Code)
	assert.Contains(s.T(), rr.Body.String(), "resource not found")

	var count int64
	require.NoError(s.T(), s.service.DB.Model(&app.ActionWorkflow{}).Where("app_id = ?", otherApp.ID).Count(&count).Error)
	assert.Zero(s.T(), count)
}

func (s *CreateAppActionDeprecatedTestSuite) TestActionWritersPreserveParentAcrossCollisions() {
	owner := s.testApp
	decoy := s.service.Seeder.CreateApp(s.ctx, s.T())
	if owner.ID < decoy.ID {
		owner, decoy = decoy, owner
	}
	foreignCtx, _ := s.service.Seeder.EnsureAccount(context.Background(), s.T())
	foreignCtx, _ = s.service.Seeder.EnsureOrg(foreignCtx, s.T())
	foreignApp := s.service.Seeder.CreateApp(foreignCtx, s.T())
	s.service.Seeder.CreateActionWorkflow(foreignCtx, s.T(), foreignApp.ID)
	require.NoError(s.T(), s.service.DB.Model(owner).Update("name", foreignApp.ID).Error)
	require.NoError(s.T(), s.service.DB.Model(decoy).Update("name", owner.ID).Error)
	config := s.service.Seeder.CreateBareAppConfig(s.ctx, s.T(), owner.ID)

	for _, alias := range []string{"actions", "action-workflows"} {
		s.Run(alias, func() {
			path := "/v1/apps/" + foreignApp.ID + "/" + alias
			rr := s.makeRequest(http.MethodPost, path, CreateAppActionWorkflowRequest{Name: "collision-" + alias})
			require.Equal(s.T(), http.StatusCreated, rr.Code, rr.Body.String())
			var action app.ActionWorkflow
			require.NoError(s.T(), json.Unmarshal(rr.Body.Bytes(), &action))
			require.Equal(s.T(), owner.ID, action.AppID)
			require.Equal(s.T(), s.testOrg.ID, action.OrgID)
			var persisted app.ActionWorkflow
			require.NoError(s.T(), s.service.DB.First(&persisted, "id = ?", action.ID).Error)
			require.Equal(s.T(), owner.ID, persisted.AppID)
			require.Equal(s.T(), s.testOrg.ID, persisted.OrgID)

			rr = s.makeRequest(http.MethodGet, path, nil)
			require.Equal(s.T(), http.StatusOK, rr.Code, rr.Body.String())
			var listed []app.ActionWorkflow
			require.NoError(s.T(), json.Unmarshal(rr.Body.Bytes(), &listed))
			var ids []string
			for _, item := range listed {
				require.Equal(s.T(), owner.ID, item.AppID)
				require.Equal(s.T(), s.testOrg.ID, item.OrgID)
				ids = append(ids, item.ID)
			}
			require.Contains(s.T(), ids, action.ID)

			req := CreateActionWorkflowConfigRequest{
				AppConfigID: config.ID,
				Triggers:    []CreateActionWorkflowConfigTriggerRequest{{Type: app.ActionWorkflowTriggerTypeManual}},
				Steps:       []CreateActionWorkflowConfigStepRequest{{Name: "step", InlineContents: "echo acme"}},
			}
			rr = s.makeRequest(http.MethodPost, "/v1/apps/"+decoy.ID+"/actions/"+action.ID+"/configs", req)
			require.Equal(s.T(), http.StatusNotFound, rr.Code, rr.Body.String())
			var count int64
			require.NoError(s.T(), s.service.DB.Model(&app.ActionWorkflowConfig{}).Where(&app.ActionWorkflowConfig{ActionWorkflowID: action.ID}).Count(&count).Error)
			require.Zero(s.T(), count)

			configPath := "/v1/apps/" + foreignApp.ID + "/actions/" + action.Name + "/configs"
			if alias == "action-workflows" {
				configPath = "/v1/action-workflows/" + action.Name + "/configs"
			} else {
				sibling := s.service.Seeder.CreateActionWorkflow(s.ctx, s.T(), decoy.ID)
				require.NoError(s.T(), s.service.DB.Model(sibling).Update("name", action.Name).Error)
				siblingConfig := s.service.Seeder.CreateBareAppConfig(s.ctx, s.T(), decoy.ID)
				siblingReq := req
				siblingReq.AppConfigID = siblingConfig.ID
				rr = s.makeRequest(http.MethodPost, "/v1/apps/"+decoy.ID+"/actions/"+action.Name+"/configs", siblingReq)
				require.Equal(s.T(), http.StatusCreated, rr.Code, rr.Body.String())
				var siblingCreated app.ActionWorkflowConfig
				require.NoError(s.T(), json.Unmarshal(rr.Body.Bytes(), &siblingCreated))
				require.Equal(s.T(), sibling.ID, siblingCreated.ActionWorkflowID)
				var persistedConfig app.ActionWorkflowConfig
				require.NoError(s.T(), s.service.DB.First(&persistedConfig, "id = ?", siblingCreated.ID).Error)
				require.Equal(s.T(), sibling.ID, persistedConfig.ActionWorkflowID)
				require.Equal(s.T(), decoy.ID, persistedConfig.AppID)
				require.Equal(s.T(), siblingConfig.ID, persistedConfig.AppConfigID)
			}
			rr = s.makeRequest(http.MethodPost, configPath, req)
			require.Equal(s.T(), http.StatusCreated, rr.Code, rr.Body.String())
			var created app.ActionWorkflowConfig
			require.NoError(s.T(), json.Unmarshal(rr.Body.Bytes(), &created))
			require.Equal(s.T(), owner.ID, created.AppID)
			require.Equal(s.T(), action.ID, created.ActionWorkflowID)
			require.Equal(s.T(), config.ID, created.AppConfigID)

			var configs []app.ActionWorkflowConfig
			require.NoError(s.T(), s.service.DB.Where(&app.ActionWorkflowConfig{ActionWorkflowID: action.ID}).Find(&configs).Error)
			require.Len(s.T(), configs, 1)
			require.Equal(s.T(), created.ID, configs[0].ID)
			require.Equal(s.T(), owner.ID, configs[0].AppID)
			require.Equal(s.T(), s.testOrg.ID, configs[0].OrgID)
		})
	}
}

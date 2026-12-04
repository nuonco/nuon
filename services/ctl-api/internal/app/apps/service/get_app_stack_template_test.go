package service

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"
	"go.uber.org/fx"
	"go.uber.org/fx/fxtest"

	"github.com/nuonco/nuon/pkg/generics"
	"github.com/nuonco/nuon/pkg/shortid/domains"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/tests"
)

// GetAppStackTemplateTestSuite covers GET
// /v1/apps/{app_id}/configs/{config_id}/stack-template with
// the contract dashboard-ui consumes (TAppStackTemplate in
// BuildStep/types.ts): flat status, skip_reason, download_url and
// parameters on app.AppStackTemplate.
type GetAppStackTemplateTestSuite struct {
	tests.BaseDBTestSuite

	app     *fxtest.App
	service TestService
	router  *gin.Engine
	testOrg *app.Org
	testAcc *app.Account
	testApp *app.App
}

func TestGetAppStackTemplateSuite(t *testing.T) {
	if os.Getenv("INTEGRATION") != "true" {
		t.Skip("INTEGRATION is not set, skipping")
		return
	}

	suite.Run(t, new(GetAppStackTemplateTestSuite))
}

func (s *GetAppStackTemplateTestSuite) SetupSuite() {
	s.BaseDBTestSuite.SetupSuite()
	gin.SetMode(gin.TestMode)

	options := append(
		tests.CtlApiFXOptions(s.T()),
		fx.Provide(New),
		fx.Populate(&s.service),
	)

	s.app = fxtest.New(s.T(), options...)
	s.app.RequireStart()
	s.SetDB(s.service.DB)
}

func (s *GetAppStackTemplateTestSuite) SetupTest() {
	s.BaseDBTestSuite.SetupTest()

	ctx := context.Background()
	ctx, s.testAcc = s.service.Seeder.EnsureAccount(ctx, s.T())
	ctx, s.testOrg = s.service.Seeder.EnsureOrg(ctx, s.T())
	s.testApp = s.service.Seeder.CreateApp(ctx, s.T())

	s.router = tests.NewTestRouter(tests.RouterOptions{
		L:       s.service.L,
		DB:      s.service.DB,
		TestOrg: s.testOrg,
		TestAcc: s.testAcc,
	})

	err := s.service.AppsService.RegisterPublicRoutes(s.router)
	require.NoError(s.T(), err)
}

func (s *GetAppStackTemplateTestSuite) TearDownSuite() {
	s.app.RequireStop()
}

func (s *GetAppStackTemplateTestSuite) makeRequest(ctx context.Context, path string) *httptest.ResponseRecorder {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, path, nil)
	require.NoError(s.T(), err)

	rr := httptest.NewRecorder()
	s.router.ServeHTTP(rr, req)
	return rr
}

// stackTemplateFixtures creates everything an AppStackTemplate row needs to
// satisfy its foreign keys: an app config, an app branch, an app branch
// config and an app branch run.
type stackTemplateFixtures struct {
	cfg *app.AppConfig
	run *app.AppBranchRun
}

func (s *GetAppStackTemplateTestSuite) newStackTemplateFixtures(ctx context.Context, org *app.Org, acc *app.Account, a *app.App) stackTemplateFixtures {
	cfg := &app.AppConfig{
		OrgID:             org.ID,
		AppID:             a.ID,
		Status:            app.AppConfigStatusActive,
		StatusDescription: "test",
	}
	err := s.service.DB.WithContext(ctx).Create(cfg).Error
	require.NoError(s.T(), err)

	branch := &app.AppBranch{
		ID:          domains.NewAppBranchID(),
		OrgID:       org.ID,
		AppID:       a.ID,
		CreatedByID: acc.ID,
		Name:        "main",
		ManagedBy:   app.AppBranchManagedByManually,
	}
	err = s.service.DB.WithContext(ctx).Create(branch).Error
	require.NoError(s.T(), err)

	branchConfig := &app.AppBranchConfig{
		ID:          domains.NewAppBranchConfigID(),
		OrgID:       org.ID,
		AppBranchID: branch.ID,
		CreatedByID: acc.ID,
	}
	err = s.service.DB.WithContext(ctx).Create(branchConfig).Error
	require.NoError(s.T(), err)

	run := &app.AppBranchRun{
		ID:                domains.NewAppBranchRunID(),
		OrgID:             org.ID,
		AppBranchID:       branch.ID,
		AppBranchConfigID: branchConfig.ID,
		CreatedByID:       acc.ID,
		Status:            "pending",
		RunType:           app.AppBranchRunTypeManual,
		AppConfigID:       cfg.ID,
	}
	err = s.service.DB.WithContext(ctx).Create(run).Error
	require.NoError(s.T(), err)

	return stackTemplateFixtures{cfg: cfg, run: run}
}

// TestGetAppStackTemplate_Built verifies that an org member fetching a
// built template gets 200 with the metadata and download URL the
// dashboard expects.
func (s *GetAppStackTemplateTestSuite) TestGetAppStackTemplate_Built() {
	ctx := context.Background()
	ctx, s.testAcc = s.service.Seeder.EnsureAccount(ctx, s.T())
	ctx, s.testOrg = s.service.Seeder.EnsureOrg(ctx, s.T())

	fixtures := s.newStackTemplateFixtures(ctx, s.testOrg, s.testAcc, s.testApp)
	cfg := fixtures.cfg

	template := &app.AppStackTemplate{
		OrgID:          s.testOrg.ID,
		AppID:          s.testApp.ID,
		AppConfigID:    cfg.ID,
		AppBranchRunID: fixtures.run.ID,
		Platform:       app.CloudPlatformAWS,
		Status:         app.NewCompositeStatus(ctx, app.StatusSuccess),
		Checksum:       "deadbeef",
		TemplateURL:    "https://example-bucket.s3.amazonaws.com/templates/stack.json",
		Parameters: []app.AppStackTemplateParameter{
			{
				Name:   "InstallID",
				Type:   "String",
				Secret: false,
				Source: app.AppStackTemplateParameterSourceInstall,
			},
		},
	}
	err := s.service.DB.WithContext(ctx).Create(template).Error
	require.NoError(s.T(), err)

	cfg.StackTemplateID = generics.NewNullString(template.ID)
	err = s.service.DB.WithContext(ctx).Save(cfg).Error
	require.NoError(s.T(), err)

	rr := s.makeRequest(ctx, "/v1/apps/"+s.testApp.ID+"/configs/"+cfg.ID+"/stack-template")
	if rr.Code != http.StatusOK {
		s.T().Logf("Status: %d, Body: %s", rr.Code, rr.Body.String())
	}
	require.Equal(s.T(), http.StatusOK, rr.Code)

	var resp app.AppStackTemplate
	err = json.Unmarshal(rr.Body.Bytes(), &resp)
	require.NoError(s.T(), err)

	assert.Equal(s.T(), template.ID, resp.ID)
	assert.Equal(s.T(), cfg.ID, resp.AppConfigID)
	assert.Equal(s.T(), app.StatusSuccess, resp.StatusValue)
	assert.Empty(s.T(), resp.SkipReason)
	assert.NotEmpty(s.T(), resp.DownloadURL)
	assert.Len(s.T(), resp.Parameters, 1)
}

// TestGetAppStackTemplate_Skipped verifies that a skipped template still
// returns 200, with status "skipped" and the recorded skip reason.
func (s *GetAppStackTemplateTestSuite) TestGetAppStackTemplate_Skipped() {
	ctx := context.Background()
	ctx, s.testAcc = s.service.Seeder.EnsureAccount(ctx, s.T())
	ctx, s.testOrg = s.service.Seeder.EnsureOrg(ctx, s.T())

	fixtures := s.newStackTemplateFixtures(ctx, s.testOrg, s.testAcc, s.testApp)
	cfg := fixtures.cfg

	template := &app.AppStackTemplate{
		OrgID:          s.testOrg.ID,
		AppID:          s.testApp.ID,
		AppConfigID:    cfg.ID,
		AppBranchRunID: fixtures.run.ID,
		Platform:       app.CloudPlatformAWS,
		Status:         app.NewCompositeStatus(ctx, app.AppStackTemplateStatusSkipped),
		SkipReason:     "permissions config references install state that cannot be substituted",
	}
	err := s.service.DB.WithContext(ctx).Create(template).Error
	require.NoError(s.T(), err)

	cfg.StackTemplateID = generics.NewNullString(template.ID)
	err = s.service.DB.WithContext(ctx).Save(cfg).Error
	require.NoError(s.T(), err)

	rr := s.makeRequest(ctx, "/v1/apps/"+s.testApp.ID+"/configs/"+cfg.ID+"/stack-template")
	if rr.Code != http.StatusOK {
		s.T().Logf("Status: %d, Body: %s", rr.Code, rr.Body.String())
	}
	require.Equal(s.T(), http.StatusOK, rr.Code)

	var resp app.AppStackTemplate
	err = json.Unmarshal(rr.Body.Bytes(), &resp)
	require.NoError(s.T(), err)

	assert.Equal(s.T(), app.AppStackTemplateStatusSkipped, resp.StatusValue)
	assert.Equal(s.T(), "permissions config references install state that cannot be substituted", resp.SkipReason)
	assert.Empty(s.T(), resp.DownloadURL)
}

// TestGetAppStackTemplate_NoTemplate verifies that an app config without a
// StackTemplateID returns 404.
func (s *GetAppStackTemplateTestSuite) TestGetAppStackTemplate_NoTemplate() {
	ctx := context.Background()
	ctx, s.testAcc = s.service.Seeder.EnsureAccount(ctx, s.T())
	ctx, s.testOrg = s.service.Seeder.EnsureOrg(ctx, s.T())

	fixtures := s.newStackTemplateFixtures(ctx, s.testOrg, s.testAcc, s.testApp)
	cfg := fixtures.cfg

	rr := s.makeRequest(ctx, "/v1/apps/"+s.testApp.ID+"/configs/"+cfg.ID+"/stack-template")
	if rr.Code != http.StatusNotFound {
		s.T().Logf("Status: %d, Body: %s", rr.Code, rr.Body.String())
	}
	assert.Equal(s.T(), http.StatusNotFound, rr.Code)
}

// TestGetAppStackTemplate_ConfigInAnotherOrg verifies that an app config
// belonging to another org returns 404, not the other org's template.
func (s *GetAppStackTemplateTestSuite) TestGetAppStackTemplate_ConfigInAnotherOrg() {
	otherCtx := context.Background()
	otherCtx, otherAcc := s.service.Seeder.EnsureAccount(otherCtx, s.T())
	otherCtx, otherOrg := s.service.Seeder.EnsureOrg(otherCtx, s.T())
	otherApp := s.service.Seeder.CreateApp(otherCtx, s.T())

	fixtures := s.newStackTemplateFixtures(otherCtx, otherOrg, otherAcc, otherApp)
	otherCfg := fixtures.cfg

	otherTemplate := &app.AppStackTemplate{
		OrgID:          otherOrg.ID,
		AppID:          otherApp.ID,
		AppConfigID:    otherCfg.ID,
		AppBranchRunID: fixtures.run.ID,
		Platform:       app.CloudPlatformAWS,
		Status:         app.NewCompositeStatus(otherCtx, app.StatusSuccess),
		Checksum:       "deadbeef",
		TemplateURL:    "https://example-bucket.s3.amazonaws.com/templates/stack.json",
	}
	err := s.service.DB.WithContext(otherCtx).Create(otherTemplate).Error
	require.NoError(s.T(), err)

	otherCfg.StackTemplateID = generics.NewNullString(otherTemplate.ID)
	err = s.service.DB.WithContext(otherCtx).Save(otherCfg).Error
	require.NoError(s.T(), err)

	// query with the suite's (different) org
	ctx := context.Background()
	ctx, s.testAcc = s.service.Seeder.EnsureAccount(ctx, s.T())
	ctx, s.testOrg = s.service.Seeder.EnsureOrg(ctx, s.T())

	rr := s.makeRequest(ctx, "/v1/apps/"+otherApp.ID+"/configs/"+otherCfg.ID+"/stack-template")
	if rr.Code != http.StatusNotFound {
		s.T().Logf("Status: %d, Body: %s", rr.Code, rr.Body.String())
	}
	assert.Equal(s.T(), http.StatusNotFound, rr.Code)
}

// TestGetAppStackTemplate_MissingConfig verifies that an unknown app config ID
// returns 404.
func (s *GetAppStackTemplateTestSuite) TestGetAppStackTemplate_MissingConfig() {
	ctx := context.Background()

	rr := s.makeRequest(ctx, "/v1/apps/"+s.testApp.ID+"/configs/"+domains.NewAppStackTemplateID()+"/stack-template")
	if rr.Code != http.StatusNotFound {
		s.T().Logf("Status: %d, Body: %s", rr.Code, rr.Body.String())
	}
	assert.Equal(s.T(), http.StatusNotFound, rr.Code)
}

// TestGetAppStackTemplate_MissingTemplate verifies that an app config whose
// StackTemplateID names a row that does not exist returns 404.
func (s *GetAppStackTemplateTestSuite) TestGetAppStackTemplate_MissingTemplate() {
	ctx := context.Background()
	ctx, s.testAcc = s.service.Seeder.EnsureAccount(ctx, s.T())
	ctx, s.testOrg = s.service.Seeder.EnsureOrg(ctx, s.T())

	fixtures := s.newStackTemplateFixtures(ctx, s.testOrg, s.testAcc, s.testApp)
	cfg := fixtures.cfg

	cfg.StackTemplateID = generics.NewNullString(domains.NewAppStackTemplateID())
	err := s.service.DB.WithContext(ctx).Save(cfg).Error
	require.NoError(s.T(), err)

	rr := s.makeRequest(ctx, "/v1/apps/"+s.testApp.ID+"/configs/"+cfg.ID+"/stack-template")
	if rr.Code != http.StatusNotFound {
		s.T().Logf("Status: %d, Body: %s", rr.Code, rr.Body.String())
	}
	assert.Equal(s.T(), http.StatusNotFound, rr.Code)
}

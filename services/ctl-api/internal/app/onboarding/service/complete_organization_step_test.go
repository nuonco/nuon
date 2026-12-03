package service

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang/mock/gomock"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"
	tclient "go.temporal.io/sdk/client"
	"go.uber.org/fx"
	"go.uber.org/fx/fxtest"
	"go.uber.org/zap"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/pkg/metrics"
	"github.com/nuonco/nuon/pkg/shortid/domains"
	temporal "github.com/nuonco/nuon/pkg/temporal/client"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/onboarding/signals/activities"
	createorg "github.com/nuonco/nuon/services/ctl-api/internal/app/onboarding/signals/create_org"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/apisurface"
	authmw "github.com/nuonco/nuon/services/ctl-api/internal/middlewares/auth"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/global"
	orgmw "github.com/nuonco/nuon/services/ctl-api/internal/middlewares/org"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/account"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/tests"
	"github.com/nuonco/nuon/services/ctl-api/tests/testseed"
)

type onboardingTestDeps struct {
	fx.In

	DB                *gorm.DB `name:"psql"`
	L                 *zap.Logger
	MW                metrics.Writer
	AcctClient        *account.Client
	AuthzClient       *authz.Client
	OnboardingService *service
	Activities        *activities.Activities
	Seeder            *testseed.Seeder
}

type CompleteOrganizationStepTestSuite struct {
	tests.BaseDBTestSuite

	app     *fxtest.App
	service onboardingTestDeps
}

func TestCompleteOrganizationStepSuite(t *testing.T) {
	if os.Getenv("INTEGRATION") != "true" {
		t.Skip("INTEGRATION is not set, skipping")
		return
	}

	suite.Run(t, new(CompleteOrganizationStepTestSuite))
}

type mockWorkflowRun struct{}

func (m *mockWorkflowRun) GetID() string                                { return "mock-workflow-id" }
func (m *mockWorkflowRun) GetRunID() string                             { return "mock-run-id" }
func (m *mockWorkflowRun) Get(ctx context.Context, v interface{}) error { return nil }
func (m *mockWorkflowRun) GetWithOptions(ctx context.Context, v interface{}, o tclient.WorkflowRunGetOptions) error {
	return nil
}

func (s *CompleteOrganizationStepTestSuite) SetupSuite() {
	s.BaseDBTestSuite.SetupSuite()
	gin.SetMode(gin.TestMode)

	mockTC := temporal.NewMockClient(gomock.NewController(s.T()))
	mockTC.EXPECT().ExecuteWorkflowInNamespace(
		gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(),
	).Return(&mockWorkflowRun{}, nil).AnyTimes()

	options := append(
		tests.CtlApiFXOptionsWithMocks(tests.TestOpts{
			T:               s.T(),
			Mocks:           &tests.TestMocks{MockTC: mockTC},
			CustomValidator: true,
		}),
		fx.Provide(NewCatalog),
		fx.Provide(New),
		fx.Provide(activities.New),
		fx.Populate(&s.service),
	)

	s.app = fxtest.New(s.T(), options...)
	s.app.RequireStart()

	s.SetDB(s.service.DB)
}

func (s *CompleteOrganizationStepTestSuite) SetupTest() {
	s.BaseDBTestSuite.SetupTest()
}

func (s *CompleteOrganizationStepTestSuite) TearDownSuite() {
	s.app.RequireStop()
}

func (s *CompleteOrganizationStepTestSuite) bearerRouter() *gin.Engine {
	router := tests.NewTestRouter(tests.RouterOptions{L: s.service.L, DB: s.service.DB, AdditionalMiddlewares: []gin.HandlerFunc{
		global.New(s.service.L).Handler(),
		authmw.New(authmw.Params{L: s.service.L, DB: s.service.DB, AcctClient: s.service.AcctClient, MW: s.service.MW}).Handler(),
		orgmw.New(orgmw.Params{L: s.service.L, DB: s.service.DB, AuthzClient: s.service.AuthzClient}).Handler(),
		apisurface.New(apisurface.Params{}).Handler(permissions.APICtl),
	}})
	require.NoError(s.T(), s.service.OnboardingService.RegisterPublicRoutes(router))
	return router
}

func (s *CompleteOrganizationStepTestSuite) request(router *gin.Engine, method, path string, body any, bearer, orgID string) *httptest.ResponseRecorder {
	jsonBytes, err := json.Marshal(body)
	require.NoError(s.T(), err)
	req, err := http.NewRequest(method, path, bytes.NewBuffer(jsonBytes))
	require.NoError(s.T(), err)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+bearer)
	req.Header.Set("X-Nuon-Org-ID", orgID)
	rr := httptest.NewRecorder()
	router.ServeHTTP(rr, req)
	return rr
}

func (s *CompleteOrganizationStepTestSuite) TestCreateNewOrgRejectsFederatedToken() {
	testCases := map[string]struct {
		tokenType      app.TokenType
		wantStatus     int
		wantSignal     bool
		wantStepStatus app.OnboardingStepStatus
	}{
		"federated token": {
			tokenType:  app.TokenTypeFederated,
			wantStatus: http.StatusForbidden,
		},
		"user token": {
			tokenType:      app.TokenTypeNuon,
			wantStatus:     http.StatusOK,
			wantSignal:     true,
			wantStepStatus: app.OnboardingStepStatusInProgress,
		},
	}

	for name, tc := range testCases {
		s.Run(name, func() {
			ctx, acct := s.service.Seeder.EnsureAccount(context.Background(), s.T())
			token := s.service.Seeder.CreateToken(ctx, s.T(), acct, time.Now().Add(time.Hour))
			require.NoError(s.T(), s.service.DB.Model(token).Update("token_type", tc.tokenType).Error)
			router := s.bearerRouter()

			rr := s.request(router, http.MethodPost, "/v1/onboarding", nil, token.Token, "")
			require.Equal(s.T(), http.StatusCreated, rr.Code, rr.Body.String())
			var onboarding app.Onboarding
			require.NoError(s.T(), json.Unmarshal(rr.Body.Bytes(), &onboarding))

			rr = s.request(router, http.MethodPost, "/v1/onboarding/current/steps/organization", CompleteOrganizationStepRequest{
				Name: fmt.Sprintf("acme-%s", domains.NewOrgID()[:8]),
			}, token.Token, "")
			require.Equal(s.T(), tc.wantStatus, rr.Code, rr.Body.String())
			if tc.wantStatus == http.StatusForbidden {
				require.Contains(s.T(), rr.Body.String(), "federated tokens cannot create organizations")
			}

			foundSignal := false
			for _, qs := range tests.GetQueueSignalsByOwner(s.T(), s.service.DB, onboarding.ID) {
				if qs.Type == createorg.SignalType {
					foundSignal = true
				}
			}
			require.Equal(s.T(), tc.wantSignal, foundSignal)

			var stored app.Onboarding
			require.NoError(s.T(), s.service.DB.Where(app.Onboarding{ID: onboarding.ID}).First(&stored).Error)
			require.Equal(s.T(), tc.wantStepStatus, stored.StepStatus)
			if tc.wantSignal {
				_, org := s.service.Seeder.EnsureOrg(ctx, s.T())
				nextStep, status := string(app.OnboardingStepYourStack), string(app.OnboardingStepStatusActive)
				for range 2 {
					_, err := s.service.Activities.UpdateOnboarding(ctx, activities.UpdateOnboardingRequest{Req: &activities.UpdateOnboardingInput{
						OnboardingID: onboarding.ID, OrgID: &org.ID, CurrentStep: &nextStep, StepStatus: &status,
					}})
					require.NoError(s.T(), err)
				}
				require.NoError(s.T(), s.service.DB.Where(app.Onboarding{ID: onboarding.ID}).Take(&stored).Error)
				require.Equal(s.T(), &org.ID, stored.OrgID)
				require.Equal(s.T(), app.OnboardingStepYourStack, stored.CurrentStep)
				require.Equal(s.T(), app.OnboardingStepStatusActive, stored.StepStatus)
			}
		})
	}
}

func (s *CompleteOrganizationStepTestSuite) TestAttachExistingOrgUsesNativeMembership() {
	router := s.bearerRouter()
	for name, tc := range map[string]struct {
		member    bool
		tokenType app.TokenType
		status    int
	}{
		"member":           {true, app.TokenTypeNuon, http.StatusOK},
		"federated member": {true, app.TokenTypeFederated, http.StatusOK},
		"nonmember":        {false, app.TokenTypeNuon, http.StatusBadRequest},
	} {
		s.Run(name, func() {
			t := s.T()
			ctx, acct := s.service.Seeder.EnsureAccount(t.Context(), t)
			ctx, org := s.service.Seeder.EnsureOrg(ctx, t)
			if tc.member {
				s.grant(ctx, acct, org, permissions.OrgInspect)
			}
			token := s.service.Seeder.CreateToken(ctx, t, acct, time.Now().Add(time.Hour))
			require.NoError(t, s.service.DB.Model(token).Update("token_type", tc.tokenType).Error)
			rr := s.request(router, http.MethodPost, "/v1/onboarding", nil, token.Token, "")
			require.Equal(t, http.StatusCreated, rr.Code, rr.Body.String())
			var session app.Onboarding
			require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &session))
			rr = s.request(router, http.MethodPost, "/v1/onboarding/current/steps/organization", CompleteOrganizationStepRequest{OrgID: org.ID}, token.Token, "")
			require.Equal(t, tc.status, rr.Code, rr.Body.String())
			var stored app.Onboarding
			require.NoError(t, s.service.DB.Where(app.Onboarding{ID: session.ID}).Take(&stored).Error)
			if tc.member {
				require.Equal(t, &org.ID, stored.OrgID)
				require.Equal(t, app.OnboardingStepYourStack, stored.CurrentStep)
				rr = s.request(router, http.MethodPost, "/v1/onboarding/current/steps/your-stack",
					CompleteYourStackStepRequest{AppType: app.OnboardingAppTypeCustom, CloudProvider: "aws"}, token.Token, org.ID)
				require.Equal(t, http.StatusForbidden, rr.Code, rr.Body.String())
			} else {
				require.Nil(t, stored.OrgID)
				require.Equal(t, app.OnboardingStepOrganization, stored.CurrentStep)
			}
			require.Empty(t, tests.GetQueueSignalsByOwner(t, s.service.DB, session.ID))
		})
	}
}

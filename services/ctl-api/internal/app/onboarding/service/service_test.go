package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"time"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/pkg/shortid/domains"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/onboarding/signals/activities"
	createapp "github.com/nuonco/nuon/services/ctl-api/internal/app/onboarding/signals/create_app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/tests"
)

func (s *CompleteOrganizationStepTestSuite) grant(ctx context.Context, acct *app.Account, org *app.Org, op permissions.OperationID) {
	t := s.T()
	role := app.RoleDefinition{OrgID: org.ID, Title: "Acme onboarding capability", Description: "One org capability",
		Permissions: []permissions.PermissionRef{op.Ref()}, Scopes: []permissions.ResourceKind{permissions.KindOrg}}
	require.NoError(t, s.service.DB.WithContext(ctx).Create(&role).Error)
	require.NoError(t, s.service.DB.WithContext(ctx).Create(&app.RoleBinding{OrgID: org.ID,
		PrincipalType: app.BindingPrincipalAccount, PrincipalID: acct.ID, RoleID: role.ID,
		ScopeKind: permissions.KindOrg, ScopeID: org.ID, Source: app.BindingSourceCustomer}).Error)
}

func (s *CompleteOrganizationStepTestSuite) TestNativeOnboardingSteps() {
	router := s.bearerRouter()
	for path, step := range map[string]app.OnboardingStep{
		"your-stack": app.OnboardingStepYourStack, "install": app.OnboardingStepInstall,
		"deploy": app.OnboardingStepDeploy, "get-started": app.OnboardingStepGetStarted,
	} {
		s.Run(path, func() {
			for name, tc := range map[string]struct {
				op                  permissions.OperationID
				foreign, unattached bool
				status              int
			}{
				"allowed":               {op: permissions.OnboardingManage, status: http.StatusOK},
				"wrong capability":      {op: permissions.OrgInspect, status: http.StatusForbidden},
				"different session org": {op: permissions.OnboardingManage, foreign: true, status: http.StatusNotFound},
				"unattached session":    {op: permissions.OnboardingManage, unattached: true, status: http.StatusNotFound},
			} {
				s.Run(name, func() {
					t := s.T()
					ctx, acct := s.service.Seeder.EnsureAccount(t.Context(), t)
					ctx, org := s.service.Seeder.EnsureOrg(ctx, t)
					s.grant(ctx, acct, org, tc.op)
					token := s.service.Seeder.CreateToken(ctx, t, acct, time.Now().Add(time.Hour))
					rr := s.request(router, http.MethodPost, "/v1/onboarding", nil, token.Token, "")
					require.Equal(t, http.StatusCreated, rr.Code, rr.Body.String())
					var session app.Onboarding
					require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &session))
					session.OrgID = &org.ID
					if tc.foreign {
						_, other := s.service.Seeder.EnsureOrg(ctx, t)
						session.OrgID = &other.ID
					}
					if tc.unattached {
						session.OrgID = nil
					}
					session.CurrentStep = step
					body := any(CompleteYourStackStepRequest{AppType: app.OnboardingAppTypeCustom, CloudProvider: "aws"})
					if step == app.OnboardingStepInstall {
						a := s.service.Seeder.CreateApp(ctx, t)
						s.service.Seeder.CreateAppConfig(ctx, t, a.ID)
						session.AppID = &a.ID
						body = CompleteInstallStepRequest{Name: "acme", InstallMode: app.OnboardingInstallModeSandbox}
					}
					require.NoError(t, s.service.DB.WithContext(ctx).Save(&session).Error)
					beforeSignals := len(tests.GetQueueSignals(t, s.service.DB))
					rr = s.request(router, http.MethodPost, "/v1/onboarding/current/steps/"+path, body, token.Token, org.ID)
					require.Equal(t, tc.status, rr.Code, rr.Body.String())
					var stored app.Onboarding
					require.NoError(t, s.service.DB.Where(app.Onboarding{ID: session.ID}).Take(&stored).Error)
					if tc.status != http.StatusOK {
						require.Equal(t, session.CurrentStep, stored.CurrentStep)
						require.Equal(t, session.StepStatus, stored.StepStatus)
						require.Equal(t, session.Status, stored.Status)
						require.Equal(t, session.OrgID, stored.OrgID)
						require.Nil(t, stored.InstallID)
						require.Nil(t, stored.CloudProvider)
						require.Len(t, tests.GetQueueSignals(t, s.service.DB), beforeSignals)
						var installs int64
						require.NoError(t, s.service.DB.Model(&app.Install{}).Where(app.Install{OrgID: org.ID}).Count(&installs).Error)
						require.Zero(t, installs)
						return
					}
					switch step {
					case app.OnboardingStepYourStack:
						require.Equal(t, app.OnboardingStepStatusInProgress, stored.StepStatus)
						require.Equal(t, "aws", *stored.CloudProvider)
						signals := tests.GetQueueSignalsByOwner(t, s.service.DB, session.ID)
						require.Len(t, signals, 1)
						require.Equal(t, createapp.SignalType, signals[0].Type)
					case app.OnboardingStepInstall:
						require.Equal(t, app.OnboardingStepDeploy, stored.CurrentStep)
						require.NotNil(t, stored.InstallID)
						require.NotNil(t, stored.WorkflowID)
						var install app.Install
						require.NoError(t, s.service.DB.Where(app.Install{ID: *stored.InstallID}).Take(&install).Error)
						require.Equal(t, org.ID, install.OrgID)
						require.Equal(t, *session.AppID, install.AppID)
						var workflow app.Workflow
						require.NoError(t, s.service.DB.Where(app.Workflow{ID: *stored.WorkflowID}).Take(&workflow).Error)
						require.Equal(t, install.ID, workflow.OwnerID)
						require.Len(t, tests.GetQueueSignals(t, s.service.DB), beforeSignals+4)
					case app.OnboardingStepDeploy:
						require.Equal(t, app.OnboardingStepGetStarted, stored.CurrentStep)
					case app.OnboardingStepGetStarted:
						require.Equal(t, app.OnboardingStatusCompleted, stored.Status)
					}
				})
			}
		})
	}
}

func (s *CompleteOrganizationStepTestSuite) TestNativeOnboardingIdentity() {
	t := s.T()
	router := s.bearerRouter()
	ctx, acct := s.service.Seeder.EnsureAccount(t.Context(), t)
	token := s.service.Seeder.CreateToken(ctx, t, acct, time.Now().Add(time.Hour))
	rr := s.request(router, http.MethodPost, "/v1/onboarding", nil, token.Token, "")
	require.Equal(t, http.StatusCreated, rr.Code, rr.Body.String())
	var session app.Onboarding
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &session))
	otherCtx, other := s.service.Seeder.EnsureAccount(t.Context(), t)
	otherToken := s.service.Seeder.CreateToken(otherCtx, t, other, time.Now().Add(time.Hour))
	otherResponse := s.request(router, http.MethodPost, "/v1/onboarding", nil, otherToken.Token, "")
	require.Equal(t, http.StatusCreated, otherResponse.Code, otherResponse.Body.String())
	var otherSession app.Onboarding
	require.NoError(t, json.Unmarshal(otherResponse.Body.Bytes(), &otherSession))
	for name, tc := range map[string]struct {
		method, path string
		status       int
	}{
		"idempotent create": {http.MethodPost, "/v1/onboarding", http.StatusOK},
		"read own":          {http.MethodGet, "/v1/onboarding/current", http.StatusOK},
		"unauthenticated":   {http.MethodGet, "/v1/onboarding/current", http.StatusUnauthorized},
	} {
		s.Run(name, func() {
			bearer := token.Token
			if tc.status == http.StatusUnauthorized {
				bearer = ""
			}
			rr := s.request(router, tc.method, tc.path, nil, bearer, "")
			require.Equal(s.T(), tc.status, rr.Code, rr.Body.String())
			if tc.status == http.StatusOK {
				var got app.Onboarding
				require.NoError(s.T(), json.Unmarshal(rr.Body.Bytes(), &got))
				require.Equal(s.T(), session.ID, got.ID)
			}
		})
	}
	service := s.service.Seeder.CreateServiceAccount(t.Context(), t, "onboarding-service")
	serviceToken := s.service.Seeder.CreateToken(t.Context(), t, service, time.Now().Add(time.Hour))
	for _, path := range []string{"/v1/onboarding", "/v1/onboarding/current/steps/organization"} {
		rr := s.request(router, http.MethodPost, path, map[string]any{"org_name": "acme"}, serviceToken.Token, "")
		require.Equal(t, http.StatusForbidden, rr.Code, rr.Body.String())
	}
	var serviceSessions int64
	require.NoError(t, s.service.DB.Model(&app.Onboarding{}).Where(app.Onboarding{AccountID: service.ID}).Count(&serviceSessions).Error)
	require.Zero(t, serviceSessions)
	rr = s.request(router, http.MethodDelete, "/v1/onboarding/current", nil, token.Token, "")
	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
	var stored app.Onboarding
	require.NoError(t, s.service.DB.Where(app.Onboarding{ID: session.ID}).Take(&stored).Error)
	require.Equal(t, app.OnboardingStatusAbandoned, stored.Status)
	var untouched app.Onboarding
	require.NoError(t, s.service.DB.Where(app.Onboarding{ID: otherSession.ID}).Take(&untouched).Error)
	require.Equal(t, app.OnboardingStatusActive, untouched.Status)
}

func (s *CompleteOrganizationStepTestSuite) TestOnboardingSetupKeepsAuthorizedOrg() {
	for name, appType := range map[string]app.OnboardingAppType{
		"custom": app.OnboardingAppTypeCustom, "example": app.OnboardingAppTypeExample,
	} {
		s.Run(name, func() {
			t := s.T()
			router := s.bearerRouter()
			ctx, acct := s.service.Seeder.EnsureAccount(t.Context(), t)
			ctx, org := s.service.Seeder.EnsureOrg(ctx, t)
			_, other := s.service.Seeder.EnsureOrg(ctx, t)
			s.grant(ctx, acct, org, permissions.OnboardingManage)
			s.grant(ctx, acct, other, permissions.OrgInspect)
			token := s.service.Seeder.CreateToken(ctx, t, acct, time.Now().Add(time.Hour))
			rr := s.request(router, http.MethodPost, "/v1/onboarding", nil, token.Token, "")
			require.Equal(t, http.StatusCreated, rr.Code, rr.Body.String())
			var session app.Onboarding
			require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &session))
			// Selection can change freely before app setup is accepted.
			for _, orgID := range []string{org.ID, other.ID, org.ID} {
				rr = s.request(router, http.MethodPost, "/v1/onboarding/current/steps/organization",
					CompleteOrganizationStepRequest{OrgID: orgID}, token.Token, "")
				require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
			}
			profile := CompleteYourStackStepRequest{AppType: appType, CloudProvider: "aws", ExampleAppSlug: "acme"}
			rr = s.request(router, http.MethodPost, "/v1/onboarding/current/steps/your-stack", profile, token.Token, org.ID)
			require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
			rr = s.request(router, http.MethodPost, "/v1/onboarding/current/steps/your-stack", profile, token.Token, org.ID)
			require.Equal(t, http.StatusConflict, rr.Code, rr.Body.String())
			for _, failed := range []bool{false, true} {
				if failed {
					stepStatus := string(app.OnboardingStepStatusError)
					_, err := s.service.Activities.UpdateOnboarding(ctx, activities.UpdateOnboardingRequest{Req: &activities.UpdateOnboardingInput{
						OnboardingID: session.ID, StepStatus: &stepStatus,
					}})
					require.NoError(t, err)
				}
				rr = s.request(router, http.MethodPost, "/v1/onboarding/current/steps/organization",
					CompleteOrganizationStepRequest{OrgID: other.ID}, token.Token, "")
				require.Equal(t, http.StatusConflict, rr.Code, rr.Body.String())
			}
			// Retrying setup stays in the originally authorized org.
			rr = s.request(router, http.MethodPost, "/v1/onboarding/current/steps/your-stack", profile, token.Token, org.ID)
			require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
			signals := tests.GetQueueSignalsByOwner(t, s.service.DB, session.ID)
			require.Len(t, signals, 2)
			for _, queued := range signals {
				require.Equal(t, createapp.SignalType, queued.Type)
			}
			for _, callbackOrgID := range []string{org.ID, other.ID} {
				_, err := s.service.Activities.UpdateOnboarding(ctx, activities.UpdateOnboardingRequest{Req: &activities.UpdateOnboardingInput{
					OnboardingID: session.ID, OrgID: &callbackOrgID,
				}})
				require.Error(t, err)
			}
			loaded, err := s.service.Activities.GetOnboarding(ctx, activities.GetOnboardingRequest{OnboardingID: session.ID})
			require.NoError(t, err)
			require.Equal(t, &org.ID, loaded.OrgID)
			created, err := s.service.Activities.CreateOnboardingApp(ctx, activities.CreateOnboardingAppRequest{
				OrgID: *loaded.OrgID, AppName: "acme", CreateBranch: appType == app.OnboardingAppTypeExample,
			})
			require.NoError(t, err)
			_, err = s.service.Activities.UpdateOnboarding(ctx, activities.UpdateOnboardingRequest{Req: &activities.UpdateOnboardingInput{
				OnboardingID: session.ID, AppID: &created.AppID,
			}})
			require.NoError(t, err)
			var createdApp app.App
			require.NoError(t, s.service.DB.Where(app.App{ID: created.AppID}).Take(&createdApp).Error)
			require.Equal(t, org.ID, createdApp.OrgID)
			var foreignApps int64
			require.NoError(t, s.service.DB.Model(&app.App{}).Where(app.App{OrgID: other.ID}).Count(&foreignApps).Error)
			require.Zero(t, foreignApps)
			stepStatus := string(app.OnboardingStepStatusError)
			_, err = s.service.Activities.UpdateOnboarding(ctx, activities.UpdateOnboardingRequest{Req: &activities.UpdateOnboardingInput{
				OnboardingID: session.ID, StepStatus: &stepStatus,
			}})
			require.NoError(t, err)
			rr = s.request(router, http.MethodPost, "/v1/onboarding/current/steps/your-stack", profile, token.Token, org.ID)
			require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
			rr = s.request(router, http.MethodDelete, "/v1/onboarding/current", nil, token.Token, "")
			require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
			var stored app.Onboarding
			require.NoError(t, s.service.DB.Where(app.Onboarding{ID: session.ID}).Take(&stored).Error)
			require.Equal(t, &org.ID, stored.OrgID)
			require.Equal(t, appType, stored.AppType)
			require.Equal(t, &created.AppID, stored.AppID)
			require.Equal(t, app.OnboardingStatusAbandoned, stored.Status)
		})
	}
}

func (s *CompleteOrganizationStepTestSuite) TestConcurrentOnboardingOrgSelectionAndSetup() {
	for _, first := range []string{"organization", "your-stack"} {
		s.Run(first+" wins", func() {
			t := s.T()
			router := s.bearerRouter()
			ctx, acct := s.service.Seeder.EnsureAccount(t.Context(), t)
			ctx, org := s.service.Seeder.EnsureOrg(ctx, t)
			_, other := s.service.Seeder.EnsureOrg(ctx, t)
			s.grant(ctx, acct, org, permissions.OnboardingManage)
			s.grant(ctx, acct, other, permissions.OrgInspect)
			token := s.service.Seeder.CreateToken(ctx, t, acct, time.Now().Add(time.Hour))
			rr := s.request(router, http.MethodPost, "/v1/onboarding", nil, token.Token, "")
			require.Equal(t, http.StatusCreated, rr.Code, rr.Body.String())
			var session app.Onboarding
			require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &session))
			rr = s.request(router, http.MethodPost, "/v1/onboarding/current/steps/organization", CompleteOrganizationStepRequest{OrgID: org.ID}, token.Token, "")
			require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())

			// Both handlers read the original session; control which write wins.
			type requestKey struct{}
			loaded := make(chan struct{}, 2)
			release := map[string]chan struct{}{"organization": make(chan struct{}), "your-stack": make(chan struct{})}
			var wg sync.WaitGroup
			const callback = "test:onboarding_read_barrier"
			require.NoError(t, s.service.DB.Callback().Query().After("gorm:after_query").Register(callback, func(tx *gorm.DB) {
				if value, ok := tx.Statement.Dest.(*app.Onboarding); ok && value.ID == session.ID {
					if path, ok := tx.Statement.Context.Value(requestKey{}).(string); ok {
						loaded <- struct{}{}
						<-release[path]
					}
				}
			}))
			defer func() {
				for _, ch := range release {
					select {
					case <-ch:
					default:
						close(ch)
					}
				}
				wg.Wait()
				s.service.DB.Callback().Query().Remove(callback)
			}()
			responses := make(chan *httptest.ResponseRecorder, 2)
			for path, body := range map[string]any{
				"organization": CompleteOrganizationStepRequest{OrgID: other.ID},
				"your-stack":   CompleteYourStackStepRequest{AppType: app.OnboardingAppTypeCustom, CloudProvider: "aws"},
			} {
				data, err := json.Marshal(body)
				require.NoError(t, err)
				req := httptest.NewRequest(http.MethodPost, "/v1/onboarding/current/steps/"+path, bytes.NewReader(data))
				req = req.WithContext(context.WithValue(req.Context(), requestKey{}, path))
				req.Header.Set("Content-Type", "application/json")
				req.Header.Set("Authorization", "Bearer "+token.Token)
				req.Header.Set("X-Nuon-Org-ID", org.ID)
				wg.Add(1)
				go func() {
					defer wg.Done()
					response := httptest.NewRecorder()
					router.ServeHTTP(response, req)
					responses <- response
				}()
			}
			for range 2 {
				select {
				case <-loaded:
				case <-time.After(10 * time.Second):
					t.Fatal("requests did not reach the session read barrier")
				}
			}
			order := []string{"organization", "your-stack"}
			if first == "your-stack" {
				slices.Reverse(order)
			}
			for i, path := range order {
				close(release[path])
				select {
				case response := <-responses:
					want := http.StatusOK
					if i == 1 {
						want = http.StatusConflict
					}
					require.Equal(t, want, response.Code, response.Body.String())
				case <-time.After(10 * time.Second):
					t.Fatal("concurrent onboarding request did not finish")
				}
			}
			var stored app.Onboarding
			wg.Wait()
			require.NoError(t, s.service.DB.Where(app.Onboarding{ID: session.ID}).Take(&stored).Error)
			signals := tests.GetQueueSignalsByOwner(t, s.service.DB, session.ID)
			if first == "organization" {
				require.Empty(t, signals)
				require.Equal(t, &other.ID, stored.OrgID)
				require.Empty(t, stored.AppType)
			} else {
				require.Len(t, signals, 1)
				require.Equal(t, createapp.SignalType, signals[0].Type)
				require.Equal(t, &org.ID, stored.OrgID)
				require.Equal(t, app.OnboardingAppTypeCustom, stored.AppType)
			}
		})
	}
}

func (s *CompleteOrganizationStepTestSuite) TestOnboardingSetupEnqueueFailureIsAtomic() {
	for path, body := range map[string]any{
		"organization": CompleteOrganizationStepRequest{Name: "acme-" + domains.NewOrgID()},
		"your-stack":   CompleteYourStackStepRequest{AppType: app.OnboardingAppTypeCustom, CloudProvider: "aws"},
	} {
		s.Run(path, func() {
			t := s.T()
			router := s.bearerRouter()
			ctx, acct := s.service.Seeder.EnsureAccount(t.Context(), t)
			ctx, org := s.service.Seeder.EnsureOrg(ctx, t)
			s.grant(ctx, acct, org, permissions.OnboardingManage)
			token := s.service.Seeder.CreateToken(ctx, t, acct, time.Now().Add(time.Hour))
			rr := s.request(router, http.MethodPost, "/v1/onboarding", nil, token.Token, "")
			require.Equal(t, http.StatusCreated, rr.Code, rr.Body.String())
			var session app.Onboarding
			require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &session))
			if path == "your-stack" {
				rr = s.request(router, http.MethodPost, "/v1/onboarding/current/steps/organization", CompleteOrganizationStepRequest{OrgID: org.ID}, token.Token, "")
				require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
				require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &session))
			}
			const callback = "test:reject_onboarding_enqueue"
			require.NoError(t, s.service.DB.Callback().Create().Before("gorm:create").Register(callback, func(tx *gorm.DB) {
				if queued, ok := tx.Statement.Dest.(*app.QueueSignal); ok && queued.OwnerID == session.ID {
					tx.AddError(errors.New("queue persistence failed"))
				}
			}))
			defer s.service.DB.Callback().Create().Remove(callback)
			rr = s.request(router, http.MethodPost, "/v1/onboarding/current/steps/"+path, body, token.Token, org.ID)
			require.Equal(t, http.StatusInternalServerError, rr.Code, rr.Body.String())
			var stored app.Onboarding
			require.NoError(t, s.service.DB.Where(app.Onboarding{ID: session.ID}).Take(&stored).Error)
			require.Equal(t, session.OrgID, stored.OrgID)
			require.Equal(t, session.StepStatus, stored.StepStatus)
			require.Equal(t, session.CurrentStep, stored.CurrentStep)
			require.Empty(t, stored.AppType)
			require.Nil(t, stored.CloudProvider)
			require.Empty(t, tests.GetQueueSignalsByOwner(t, s.service.DB, session.ID))
			require.NoError(t, s.service.DB.Callback().Create().Remove(callback))
			rr = s.request(router, http.MethodPost, "/v1/onboarding/current/steps/"+path, body, token.Token, org.ID)
			require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
			require.Len(t, tests.GetQueueSignalsByOwner(t, s.service.DB, session.ID), 1)
		})
	}
}

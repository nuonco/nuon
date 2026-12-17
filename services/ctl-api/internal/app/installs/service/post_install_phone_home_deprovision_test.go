package service

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/account"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz"
	"github.com/nuonco/nuon/services/ctl-api/tests"
)

type deprovisionFixture struct {
	install      *app.Install
	stackVersion *app.InstallStackVersion
	token        *app.Token
}

func (s *InstallsServiceTestSuite) newDeprovisionFixture() deprovisionFixture {
	install := s.createTestInstallWithActiveRunner()
	stackVersion := s.deps.Seeder.CreateInstallStackVersion(
		s.ctx, s.T(), install.ID, install.InstallStack.ID, install.AppConfigID,
	)

	client := account.New(account.Params{
		DB:          s.deps.DB,
		AuthzClient: authz.New(authz.Params{DB: s.deps.DB}),
	})
	binding, err := client.EnsurePhoneHomeServiceAccount(
		s.ctx, stackVersion.OrgID, stackVersion.InstallStackID, stackVersion.ID,
	)
	require.NoError(s.T(), err)

	now := time.Now()
	token := &app.Token{
		CreatedByID: s.testAcc.ID,
		AccountID:   binding.AccountID,
		Token:       "deprovision-phone-home-token-" + install.ID,
		TokenType:   app.TokenTypeNuon,
		ExpiresAt:   now.Add(time.Hour),
		IssuedAt:    now,
		Issuer:      "test",
	}
	require.NoError(s.T(), s.deps.DB.WithContext(s.ctx).Create(token).Error)
	require.NoError(s.T(), s.deps.DB.WithContext(s.ctx).
		Model(stackVersion).
		Update("phone_home_token_id", token.ID).Error)
	stackVersion.PhoneHomeTokenID = token.ID

	return deprovisionFixture{install: install, stackVersion: stackVersion, token: token}
}

func (s *InstallsServiceTestSuite) forgetInstallAndCredentials(f deprovisionFixture) {
	require.NoError(s.T(), s.deps.DB.WithContext(s.ctx).Transaction(func(tx *gorm.DB) error {
		if err := account.New(account.Params{DB: tx}).DeleteInstallServiceAccounts(s.ctx, f.install.ID); err != nil {
			return err
		}
		return tx.Delete(&app.Install{ID: f.install.ID}).Error
	}))

	var live int64
	require.NoError(s.T(), s.deps.DB.WithContext(s.ctx).Model(&app.Token{}).
		Where(app.Token{ID: f.token.ID}).Count(&live).Error)
	require.Zero(s.T(), live, "the phone home token is soft-deleted with the install")
}

func (s *InstallsServiceTestSuite) postDeprovision(installID, phoneHomeID, authHeader string) *httptest.ResponseRecorder {
	return s.postDeprovisionTo(s.installsService.RegisterPublicRoutes, installID, phoneHomeID, authHeader)
}

func (s *InstallsServiceTestSuite) postDeprovisionTo(register func(*gin.Engine) error, installID, phoneHomeID, authHeader string) *httptest.ResponseRecorder {
	return s.postDeprovisionBody(register, installID, phoneHomeID, authHeader, `{"request_id":"req-1"}`)
}

func (s *InstallsServiceTestSuite) postDeprovisionBody(register func(*gin.Engine) error, installID, phoneHomeID, authHeader, body string) *httptest.ResponseRecorder {
	router := tests.NewTestRouter(tests.RouterOptions{L: s.deps.L, DB: s.deps.DB})
	require.NoError(s.T(), register(router))

	req := httptest.NewRequest(http.MethodPost,
		"/v1/installs/"+installID+"/phone-home/"+phoneHomeID+"/deprovision",
		bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	if authHeader != "" {
		req.Header.Set("Authorization", authHeader)
	}
	rr := httptest.NewRecorder()
	router.ServeHTTP(rr, req)
	return rr
}

func (s *InstallsServiceTestSuite) TestPhoneHomeDeprovisionSucceedsForDeletedInstall() {
	f := s.newDeprovisionFixture()
	s.forgetInstallAndCredentials(f)

	rr := s.postDeprovision(f.install.ID, f.stackVersion.PhoneHomeID, "Bearer "+f.token.Token)
	require.Equal(s.T(), http.StatusOK, rr.Code, rr.Body.String())

	var resp InstallPhoneHomeDeprovisionResponse
	require.NoError(s.T(), json.Unmarshal(rr.Body.Bytes(), &resp))
	assert.True(s.T(), resp.Finished)
	assert.Equal(s.T(), app.StatusSuccess, resp.Status)
	assert.Empty(s.T(), resp.WorkflowID)

	var workflows int64
	require.NoError(s.T(), s.deps.DB.WithContext(s.ctx).Model(&app.Workflow{}).
		Where(app.Workflow{OwnerID: f.install.ID}).Count(&workflows).Error)
	assert.Zero(s.T(), workflows, "no deprovision is started for a deleted install")
}

func (s *InstallsServiceTestSuite) TestPhoneHomeDeprovisionOnRunnerAPI() {
	f := s.newDeprovisionFixture()
	s.forgetInstallAndCredentials(f)

	register := s.installsService.RegisterRunnerRoutes
	rr := s.postDeprovisionTo(register, f.install.ID, f.stackVersion.PhoneHomeID, "Bearer "+f.token.Token)
	assert.Equal(s.T(), http.StatusOK, rr.Code, rr.Body.String())

	rr = s.postDeprovisionTo(register, f.install.ID, f.stackVersion.PhoneHomeID, "")
	assert.Equal(s.T(), http.StatusUnauthorized, rr.Code, rr.Body.String())
}

func (s *InstallsServiceTestSuite) TestPhoneHomeDeprovisionRejectsUnprovenCallerForDeletedInstall() {
	f := s.newDeprovisionFixture()
	other := s.newDeprovisionFixture()
	s.forgetInstallAndCredentials(f)
	s.forgetInstallAndCredentials(other)

	for name, tc := range map[string]struct {
		installID, phoneHomeID, auth string
	}{
		"no credential":           {f.install.ID, f.stackVersion.PhoneHomeID, ""},
		"garbage token":           {f.install.ID, f.stackVersion.PhoneHomeID, "Bearer not-a-real-token"},
		"another install's token": {f.install.ID, f.stackVersion.PhoneHomeID, "Bearer " + other.token.Token},
		"wrong phone home id":     {f.install.ID, other.stackVersion.PhoneHomeID, "Bearer " + f.token.Token},
		"unknown phone home id":   {f.install.ID, "unknown-phone-home-id", "Bearer " + f.token.Token},
		"unknown install":         {"inlunknown0000000000000000", f.stackVersion.PhoneHomeID, "Bearer " + f.token.Token},
	} {
		s.Run(name, func() {
			rr := s.postDeprovision(tc.installID, tc.phoneHomeID, tc.auth)
			assert.Equal(s.T(), http.StatusUnauthorized, rr.Code, rr.Body.String())
			assert.Contains(s.T(), rr.Body.String(), "phone home authentication failed")
		})
	}
}

func (s *InstallsServiceTestSuite) TestPhoneHomeDeprovisionRejectsExpiredAndRevokedTokenForDeletedInstall() {
	expired := s.newDeprovisionFixture()
	require.NoError(s.T(), s.deps.DB.WithContext(s.ctx).Model(expired.token).
		Update("expires_at", time.Now().Add(-time.Minute)).Error)
	s.forgetInstallAndCredentials(expired)

	rr := s.postDeprovision(expired.install.ID, expired.stackVersion.PhoneHomeID, "Bearer "+expired.token.Token)
	assert.Equal(s.T(), http.StatusUnauthorized, rr.Code, rr.Body.String())

	revoked := s.newDeprovisionFixture()
	now := time.Now()
	require.NoError(s.T(), s.deps.DB.WithContext(s.ctx).Model(revoked.stackVersion).
		Update("phone_home_token_revoked_at", now).Error)
	s.forgetInstallAndCredentials(revoked)

	rr = s.postDeprovision(revoked.install.ID, revoked.stackVersion.PhoneHomeID, "Bearer "+revoked.token.Token)
	assert.Equal(s.T(), http.StatusUnauthorized, rr.Code, rr.Body.String())
}

func (s *InstallsServiceTestSuite) TestPhoneHomeDeprovisionLiveInstallStillAuthenticates() {
	f := s.newDeprovisionFixture()

	rr := s.postDeprovision(f.install.ID, f.stackVersion.PhoneHomeID, "")
	assert.Equal(s.T(), http.StatusUnauthorized, rr.Code, rr.Body.String())

	rr = s.postDeprovision(f.install.ID, f.stackVersion.PhoneHomeID, "Bearer not-a-real-token")
	assert.Equal(s.T(), http.StatusUnauthorized, rr.Code, rr.Body.String())
	assert.NotContains(s.T(), rr.Body.String(), `"finished":true`)
}

func (s *InstallsServiceTestSuite) pollDeprovision(f deprovisionFixture, requestID, workflowID string) InstallPhoneHomeDeprovisionResponse {
	return s.sendDeprovision(f, InstallPhoneHomeDeprovisionRequest{RequestID: requestID, WorkflowID: workflowID})
}

func (s *InstallsServiceTestSuite) sendDeprovision(f deprovisionFixture, req InstallPhoneHomeDeprovisionRequest) InstallPhoneHomeDeprovisionResponse {
	body, err := json.Marshal(req)
	require.NoError(s.T(), err)
	rr := s.postDeprovisionBody(s.installsService.RegisterPublicRoutes,
		f.install.ID, f.stackVersion.PhoneHomeID, "Bearer "+f.token.Token, string(body))
	require.Equal(s.T(), http.StatusOK, rr.Code, rr.Body.String())
	var resp InstallPhoneHomeDeprovisionResponse
	require.NoError(s.T(), json.Unmarshal(rr.Body.Bytes(), &resp))
	return resp
}

func (s *InstallsServiceTestSuite) createInstallWorkflow(f deprovisionFixture, typ app.WorkflowType, status app.Status) *app.Workflow {
	wf := &app.Workflow{
		OrgID: f.install.OrgID, OwnerID: f.install.ID, OwnerType: "installs", Type: typ,
		Status: app.CompositeStatus{Status: status}, ApprovalOption: app.InstallApprovalOptionPrompt,
	}
	if status != app.StatusInProgress {
		wf.FinishedAt = time.Now()
	}
	require.NoError(s.T(), s.deps.DB.WithContext(s.ctx).Create(wf).Error)
	return wf
}

func (s *InstallsServiceTestSuite) TestPhoneHomeDeprovisionSurvivesAppConfigChange() {
	f := s.newDeprovisionFixture()
	first := s.pollDeprovision(f, "req-1", "")
	require.NotEmpty(s.T(), first.WorkflowID)
	require.False(s.T(), first.Finished)

	newConfig := s.deps.Seeder.CreateBareAppConfig(s.ctx, s.T(), s.testApp.ID)
	require.NoError(s.T(), s.deps.DB.WithContext(s.ctx).Model(&app.Install{ID: f.install.ID}).
		Update("app_config_id", newConfig.ID).Error)

	assert.Equal(s.T(), first.WorkflowID, s.pollDeprovision(f, "req-1", "").WorkflowID)
	assert.Equal(s.T(), first.WorkflowID, s.pollDeprovision(f, "req-1", first.WorkflowID).WorkflowID)

	require.NoError(s.T(), s.deps.DB.WithContext(s.ctx).Model(&app.Workflow{ID: first.WorkflowID}).
		Updates(app.Workflow{FinishedAt: time.Now(), Status: app.CompositeStatus{Status: app.StatusError}}).Error)
	failed := s.pollDeprovision(f, "req-1", "")
	assert.Equal(s.T(), first.WorkflowID, failed.WorkflowID)
	assert.True(s.T(), failed.Finished)
	assert.Equal(s.T(), app.StatusError, failed.Status)

	assert.NotEqual(s.T(), first.WorkflowID, s.pollDeprovision(f, "req-2", "").WorkflowID,
		"a new delete retries a failed deprovision")
}

func (s *InstallsServiceTestSuite) TestPhoneHomeDeprovisionJoinsRunningDeprovision() {
	f := s.newDeprovisionFixture()
	running := s.createInstallWorkflow(f, app.WorkflowTypeDeprovision, app.StatusInProgress)
	s.createInstallWorkflow(f, app.WorkflowTypeActionWorkflowRun, app.StatusSuccess)

	resp := s.pollDeprovision(f, "req-1", "")
	assert.Equal(s.T(), running.ID, resp.WorkflowID)
	assert.False(s.T(), resp.Finished)

	var got app.Workflow
	require.NoError(s.T(), s.deps.DB.WithContext(s.ctx).First(&got, app.Workflow{ID: running.ID}).Error)
	assert.Equal(s.T(), app.InstallApprovalOptionApproveAll, got.ApprovalOption)
}

func (s *InstallsServiceTestSuite) TestPhoneHomeDeprovisionReusesSuccessUntilNextDeploy() {
	f := s.newDeprovisionFixture()
	done := s.createInstallWorkflow(f, app.WorkflowTypeDeprovision, app.StatusSuccess)
	s.createInstallWorkflow(f, app.WorkflowTypeActionWorkflowRun, app.StatusSuccess)

	resp := s.pollDeprovision(f, "req-1", "")
	assert.Equal(s.T(), done.ID, resp.WorkflowID)
	assert.True(s.T(), resp.Finished)

	s.createInstallWorkflow(f, app.WorkflowTypeProvision, app.StatusSuccess)
	resp = s.pollDeprovision(f, "req-2", "")
	assert.NotEqual(s.T(), done.ID, resp.WorkflowID)
	assert.False(s.T(), resp.Finished)
}

func (s *InstallsServiceTestSuite) TestPhoneHomeDeprovisionRejectsAnotherInstallsWorkflow() {
	f := s.newDeprovisionFixture()
	other := s.newDeprovisionFixture()
	foreign := s.createInstallWorkflow(other, app.WorkflowTypeDeprovision, app.StatusSuccess)

	rr := s.postDeprovisionBody(s.installsService.RegisterPublicRoutes, f.install.ID, f.stackVersion.PhoneHomeID,
		"Bearer "+f.token.Token, `{"request_id":"req-1","workflow_id":"`+foreign.ID+`"}`)
	assert.Equal(s.T(), http.StatusNotFound, rr.Code, rr.Body.String())
}

func (s *InstallsServiceTestSuite) finishWorkflow(id string, status app.Status) {
	require.NoError(s.T(), s.deps.DB.WithContext(s.ctx).Model(&app.Workflow{ID: id}).
		Updates(app.Workflow{FinishedAt: time.Now(), Status: app.CompositeStatus{Status: status}}).Error)
}

func (s *InstallsServiceTestSuite) TestPhoneHomeDeprovisionReportsFailureBetweenWaits() {
	f := s.newDeprovisionFixture()
	first := s.pollDeprovision(f, "wait-5", "")
	s.sendDeprovision(f, InstallPhoneHomeDeprovisionRequest{RequestID: "wait-5", WorkflowID: first.WorkflowID, HandOff: true})
	s.finishWorkflow(first.WorkflowID, app.StatusError)

	for range 2 {
		next := s.pollDeprovision(f, "wait-4", "")
		assert.Equal(s.T(), first.WorkflowID, next.WorkflowID, "the next wait reports the failure")
		assert.True(s.T(), next.Finished)
		assert.Equal(s.T(), app.StatusError, next.Status)
	}

	assert.NotEqual(s.T(), first.WorkflowID, s.pollDeprovision(f, "retry", "").WorkflowID,
		"retrying the delete starts over")
}

func (s *InstallsServiceTestSuite) TestPhoneHomeDeprovisionHandoffIsTakenOnce() {
	f := s.newDeprovisionFixture()
	first := s.pollDeprovision(f, "wait-5", "")
	s.sendDeprovision(f, InstallPhoneHomeDeprovisionRequest{RequestID: "wait-5", WorkflowID: first.WorkflowID, HandOff: true})
	assert.Equal(s.T(), first.WorkflowID, s.pollDeprovision(f, "wait-4", "").WorkflowID)
	s.finishWorkflow(first.WorkflowID, app.StatusCancelled)

	assert.NotEqual(s.T(), first.WorkflowID, s.pollDeprovision(f, "retry", "").WorkflowID)
}

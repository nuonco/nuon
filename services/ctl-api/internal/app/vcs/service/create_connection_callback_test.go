package service

import (
	"errors"
	"net/http"
	"time"

	"github.com/golang/mock/gomock"
	"github.com/google/go-github/v50/github"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/pkg/oidc/githubauth"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	vcshelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/vcs/helpers"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/vcs/signals/healthcheck"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
)

func (s *VCSServiceTestSuite) TestCreateConnectionCallback_Success() {
	s.mockGH.EXPECT().VerifyInstallationOwnership(gomock.Any(), "code-1", "12345").Return(nil)

	req := CreateConnectionCallbackRequest{
		OrgID:           s.testOrg.ID,
		GithubInstallID: "12345",
		Code:            "code-1",
	}

	rr := s.makeRequest(http.MethodPost, "/v1/vcs/connection-callback", req)

	if rr.Code != http.StatusCreated {
		s.T().Logf("Status: %d, Body: %s", rr.Code, rr.Body.String())
	}
	require.Equal(s.T(), http.StatusCreated, rr.Code)

	var conn app.VCSConnection
	err := s.service.DB.Where("org_id = ? AND github_install_id = ?", s.testOrg.ID, "12345").First(&conn).Error
	require.NoError(s.T(), err)
	assert.Equal(s.T(), s.testOrg.ID, conn.OrgID)
	assert.Equal(s.T(), "12345", conn.GithubInstallID)
	assert.Equal(s.T(), "12345", conn.GithubAccountID)
	assert.Equal(s.T(), "test-org", conn.GithubAccountName)
}

func (s *VCSServiceTestSuite) TestCreateConnectionCallback_NotOwned() {
	s.mockGH.EXPECT().VerifyInstallationOwnership(gomock.Any(), "code-1", "99999").
		Return(githubauth.ErrInstallationNotOwned)

	req := CreateConnectionCallbackRequest{
		OrgID:           s.testOrg.ID,
		GithubInstallID: "99999",
		Code:            "code-1",
	}

	rr := s.makeRequest(http.MethodPost, "/v1/vcs/connection-callback", req)
	require.Equal(s.T(), http.StatusForbidden, rr.Code, rr.Body.String())

	var conn app.VCSConnection
	err := s.service.DB.Where("org_id = ? AND github_install_id = ?", s.testOrg.ID, "99999").First(&conn).Error
	require.ErrorIs(s.T(), err, gorm.ErrRecordNotFound, "no connection row may be created")
}

func (s *VCSServiceTestSuite) TestCreateConnectionCallback_VerificationError() {
	s.mockGH.EXPECT().VerifyInstallationOwnership(gomock.Any(), "stale", "12345").
		Return(errors.New("github rejected oauth code: bad_verification_code"))

	req := CreateConnectionCallbackRequest{
		OrgID:           s.testOrg.ID,
		GithubInstallID: "12345",
		Code:            "stale",
	}

	rr := s.makeRequest(http.MethodPost, "/v1/vcs/connection-callback", req)
	require.Equal(s.T(), http.StatusInternalServerError, rr.Code, rr.Body.String())

	var conn app.VCSConnection
	err := s.service.DB.Where("org_id = ? AND github_install_id = ?", s.testOrg.ID, "12345").First(&conn).Error
	require.ErrorIs(s.T(), err, gorm.ErrRecordNotFound)
}

func (s *VCSServiceTestSuite) TestCreateConnectionCallback_MissingCode() {
	// No VerifyInstallationOwnership expectation: a missing code must fail
	// before GitHub is consulted.

	req := CreateConnectionCallbackRequest{
		OrgID:           s.testOrg.ID,
		GithubInstallID: "12345",
	}

	rr := s.makeRequest(http.MethodPost, "/v1/vcs/connection-callback", req)
	require.Equal(s.T(), http.StatusBadRequest, rr.Code, rr.Body.String())

	var conn app.VCSConnection
	err := s.service.DB.Where("org_id = ? AND github_install_id = ?", s.testOrg.ID, "12345").First(&conn).Error
	require.ErrorIs(s.T(), err, gorm.ErrRecordNotFound)
}

func (s *VCSServiceTestSuite) TestCreateConnectionCallback_OwnershipCheckDisabled() {
	s.withOwnershipCheckDisabled()

	req := CreateConnectionCallbackRequest{
		OrgID:           s.testOrg.ID,
		GithubInstallID: "12345",
	}

	rr := s.makeRequest(http.MethodPost, "/v1/vcs/connection-callback", req)
	require.Equal(s.T(), http.StatusCreated, rr.Code, rr.Body.String())
}

func (s *VCSServiceTestSuite) TestCreateConnectionCallback_MissingFields() {
	req := map[string]interface{}{} // Empty request missing required fields

	rr := s.makeRequest(http.MethodPost, "/v1/vcs/connection-callback", req)

	if rr.Code != http.StatusBadRequest {
		s.T().Logf("Status: %d, Body: %s", rr.Code, rr.Body.String())
	}
	require.Equal(s.T(), http.StatusBadRequest, rr.Code)
}

func (s *VCSServiceTestSuite) TestNativeCallbackBodyOrganization() {
	for name, tc := range map[string]struct {
		noHeader, headerGrantOnly, wrongCapability, readOnly, disabled, notOwned, skipOwnership bool
		status                                                                                  int
	}{
		"no header":              {noHeader: true, status: http.StatusCreated},
		"different header org":   {status: http.StatusCreated},
		"only header org grant":  {headerGrantOnly: true, status: http.StatusForbidden},
		"wrong capability":       {wrongCapability: true, status: http.StatusForbidden},
		"read-only credential":   {readOnly: true, status: http.StatusForbidden},
		"callback disabled":      {disabled: true, status: http.StatusForbidden},
		"installation not owned": {notOwned: true, status: http.StatusForbidden},
		"ownership flag":         {skipOwnership: true, status: http.StatusCreated},
	} {
		s.Run(name, func() {
			t := s.T()
			ctx, caller := s.service.Seeder.EnsureAccount(t.Context(), t)
			ctx, bodyOrg := s.service.Seeder.EnsureOrg(ctx, t)
			_, headerOrg := s.service.Seeder.EnsureOrg(ctx, t)
			grantOrg, op := bodyOrg, permissions.VCSConnectionCreate
			if tc.headerGrantOnly {
				grantOrg = headerOrg
			}
			if tc.wrongCapability {
				op = permissions.VCSConnectionRead
			}
			s.grant(ctx, caller, grantOrg, op)
			token := s.service.Seeder.CreateToken(ctx, t, caller, time.Now().Add(time.Hour))
			if tc.readOnly {
				require.NoError(t, s.service.DB.Model(token).Updates(app.Token{TokenType: app.TokenTypeOAuth, Role: string(app.RoleTypeOrgReadOnly)}).Error)
			}
			gh := vcshelpers.NewMockGithubClient(gomock.NewController(t))
			if tc.notOwned {
				gh.EXPECT().VerifyInstallationOwnership(gomock.Any(), "acme-code", "12345").Return(githubauth.ErrInstallationNotOwned)
			}
			if tc.status == http.StatusCreated {
				if !tc.skipOwnership {
					gh.EXPECT().VerifyInstallationOwnership(gomock.Any(), "acme-code", "12345").Return(nil)
				}
				gh.EXPECT().GetInstallationAccount(gomock.Any(), "12345").Return(&github.User{ID: github.Int64(67890), Login: github.String("acme")}, nil)
			}
			svc := *s.vcsService
			svc.ghClient, svc.disableConnectionCallback, svc.disableOwnershipCheck = gh, tc.disabled, tc.skipOwnership
			header := headerOrg.ID
			if tc.noHeader {
				header = ""
			}
			body := CreateConnectionCallbackRequest{OrgID: bodyOrg.ID, GithubInstallID: "12345", Code: "acme-code"}
			rr := s.bearerRequest(s.bearerRouter(&svc), http.MethodPost, "/v1/vcs/connection-callback", body, token.Token, header)
			require.Equal(t, tc.status, rr.Code, rr.Body.String())
			var connections []app.VCSConnection
			require.NoError(t, s.service.DB.Where(app.VCSConnection{CreatedByID: caller.ID}).Find(&connections).Error)
			var queues []app.Queue
			require.NoError(t, s.service.DB.Where(app.Queue{CreatedByID: caller.ID}).Find(&queues).Error)
			if tc.status != http.StatusCreated {
				require.Empty(t, connections)
				require.Empty(t, queues)
				return
			}
			require.Len(t, connections, 1)
			require.Equal(t, bodyOrg.ID, connections[0].OrgID)
			require.Contains(t, rr.Body.String(), connections[0].ID)
			require.Len(t, queues, 1)
			require.Equal(t, bodyOrg.ID, *queues[0].OrgID)
			require.Equal(t, connections[0].ID, queues[0].OwnerID)
			var emitter app.QueueEmitter
			require.NoError(t, s.service.DB.Where(app.QueueEmitter{QueueID: queues[0].ID, Mode: app.QueueEmitterModeCron}).Take(&emitter).Error)
			require.Equal(t, bodyOrg.ID, emitter.OrgID)
			require.Equal(t, &healthcheck.Signal{VCSConnectionID: connections[0].ID}, emitter.SignalTemplate.Signal)
		})
	}
}

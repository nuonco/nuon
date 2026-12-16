package service

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	slackclient "github.com/nuonco/nuon/services/ctl-api/internal/pkg/slack/client"
	"github.com/nuonco/nuon/services/ctl-api/tests"
)

func (s *SlackServiceTestSuite) TestOAuthStateTarget() {
	for name, valid := range map[string]bool{"issued state": true, "invalid state": false} {
		s.Run(name, func() {
			t := s.T()
			ctx, acct := s.deps.Seeder.EnsureAccount(t.Context(), t)
			ctx, org := s.deps.Seeder.EnsureOrg(ctx, t)
			_, other := s.deps.Seeder.EnsureOrg(ctx, t)
			s.grant(ctx, acct, org, permissions.SlackConnectionStart)
			token := s.deps.Seeder.CreateToken(ctx, t, acct, time.Now().Add(time.Hour))
			rr := s.request(s.router(s.svc), http.MethodGet, "/v1/orgs/"+org.ID+"/slack/install-url", nil, token.Token, org.ID)
			require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
			var resp GetInstallURLResponse
			require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &resp))
			installURL, err := url.Parse(resp.URL)
			require.NoError(t, err)
			state := installURL.Query().Get("state")
			if !valid {
				state = "invalid-state"
			}
			svc := *s.svc
			svc.slackClient = slackclient.New(slackclient.WithHTTPClient(&http.Client{Transport: slackTransport(func(req *http.Request) (*http.Response, error) {
				require.True(t, valid, "invalid state must not reach Slack")
				require.Equal(t, "/api/oauth.v2.access", req.URL.Path)
				require.NoError(t, req.ParseForm())
				require.Equal(t, "acme-code", req.Form.Get("code"))
				return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Request: req,
					Body: io.NopCloser(strings.NewReader(`{"ok":true,"access_token":"acme-new-bot-secret","team":{"id":"` + org.ID + `","name":"acme"}}`))}, nil
			})}))
			router := tests.NewTestRouter(tests.RouterOptions{L: s.deps.L, DB: s.deps.DB})
			require.NoError(t, svc.RegisterSlackRoutes(router))
			req := httptest.NewRequest(http.MethodGet, "/slack/oauth/callback?code=acme-code&state="+url.QueryEscape(state)+"&org_id="+other.ID, nil)
			req.Header.Set("X-Nuon-Org-ID", other.ID)
			rr = httptest.NewRecorder()
			router.ServeHTTP(rr, req)
			var installations []app.SlackInstallation
			require.NoError(t, s.deps.DB.Where(app.SlackInstallation{InstalledByAccountID: acct.ID}).Find(&installations).Error)
			var links []app.SlackOrgLink
			require.NoError(t, s.deps.DB.Where(app.SlackOrgLink{LinkedByAccountID: acct.ID}).Find(&links).Error)
			if !valid {
				require.Equal(t, http.StatusUnauthorized, rr.Code)
				require.Empty(t, installations)
				require.Empty(t, links)
				return
			}
			require.Equal(t, http.StatusFound, rr.Code, rr.Body.String())
			require.Equal(t, "https://app.example.com/"+org.ID+"/slack?slack=installed", rr.Header().Get("Location"))
			require.Len(t, installations, 1)
			require.Equal(t, "acme-new-bot-secret", installations[0].BotAccessToken)
			require.Len(t, links, 1)
			require.Equal(t, org.ID, links[0].OrgID)
			require.Equal(t, installations[0].TeamID, links[0].TeamID)
			require.Equal(t, app.SlackOrgLinkStatusVerified, links[0].Status)
		})
	}
}

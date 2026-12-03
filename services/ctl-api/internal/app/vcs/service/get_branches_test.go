package service

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"time"

	"github.com/google/go-github/v50/github"
	"github.com/stretchr/testify/require"
	"golang.org/x/oauth2"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	vcshelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/vcs/helpers"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
)

type githubTransport func(*http.Request) (*http.Response, error)

func (f githubTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func (s *VCSServiceTestSuite) TestNativeBranchRead() {
	for name, tc := range map[string]struct {
		wrongCapability, foreign bool
		status                   int
	}{
		"allowed":            {status: http.StatusOK},
		"wrong capability":   {wrongCapability: true, status: http.StatusForbidden},
		"foreign connection": {foreign: true, status: http.StatusNotFound},
	} {
		s.Run(name, func() {
			t := s.T()
			ctx, caller := s.service.Seeder.EnsureAccount(t.Context(), t)
			ctx, org := s.service.Seeder.EnsureOrg(ctx, t)
			_, other := s.service.Seeder.EnsureOrg(ctx, t)
			op := permissions.VCSConnectionRead
			if tc.wrongCapability {
				op = permissions.VCSConnectionDelete
			}
			s.grant(ctx, caller, org, op)
			conn := app.VCSConnection{OrgID: org.ID, GithubInstallID: "12345"}
			if tc.foreign {
				conn.OrgID = other.ID
			}
			require.NoError(t, s.service.DB.WithContext(ctx).Create(&conn).Error)
			client := &http.Client{Transport: githubTransport(func(req *http.Request) (*http.Response, error) {
				require.Equal(t, http.StatusOK, tc.status, "denied requests must not reach GitHub")
				body := `{"token":"acme-install-token"}`
				header := make(http.Header)
				if req.Method == http.MethodPost {
					require.Equal(t, "/app/installations/12345/access_tokens", req.URL.Path)
				} else {
					require.Equal(t, "/repos/acme/example/branches", req.URL.Path)
					require.Equal(t, "Bearer acme-install-token", req.Header.Get("Authorization"))
					body = `[{"name":"main"}]`
					if req.URL.Query().Get("page") == "" {
						header.Set("Link", `<https://api.github.com/repos/acme/example/branches?page=2>; rel="next"`)
					} else {
						require.Equal(t, "2", req.URL.Query().Get("page"))
						body = `[{"name":"release"}]`
					}
				}
				return &http.Response{StatusCode: http.StatusOK, Header: header, Body: io.NopCloser(strings.NewReader(body)), Request: req}, nil
			})}
			svc := *s.vcsService
			svc.helpers = vcshelpers.New(vcshelpers.Params{GhClient: github.NewClient(client)})
			router := s.bearerRouter(&svc)
			router.ContextWithFallback = true
			token := s.service.Seeder.CreateToken(ctx, t, caller, time.Now().Add(time.Hour))
			req := httptest.NewRequestWithContext(context.WithValue(t.Context(), oauth2.HTTPClient, client), http.MethodGet,
				"/v1/vcs/connections/"+conn.ID+"/branches?owner=acme&repo=example", nil)
			req.Header.Set("Authorization", "Bearer "+token.Token)
			req.Header.Set("X-Nuon-Org-ID", org.ID)
			rr := httptest.NewRecorder()
			router.ServeHTTP(rr, req)
			require.Equal(t, tc.status, rr.Code, rr.Body.String())
			if tc.status == http.StatusOK {
				var branches []Branch
				require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &branches))
				require.Equal(t, []Branch{{Name: "main"}, {Name: "release"}}, branches)
			}
		})
	}
}

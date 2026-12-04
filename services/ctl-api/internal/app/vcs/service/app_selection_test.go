package service

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/golang/mock/gomock"
	"github.com/google/go-github/v50/github"
	"github.com/stretchr/testify/require"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	vcshelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/vcs/helpers"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/roles"
)

func (s *VCSServiceTestSuite) TestAppEditorVCSSelection() {
	t := s.T()
	ctx, caller := s.service.Seeder.EnsureAccount(t.Context(), t)
	ctx, org := s.service.Seeder.EnsureOrg(ctx, t)
	_, other := s.service.Seeder.EnsureOrg(ctx, t)
	target, sibling := s.service.Seeder.CreateApp(ctx, t), s.service.Seeder.CreateApp(ctx, t)
	client := authz.New(authz.Params{DB: s.service.DB})
	require.NoError(t, client.EnsureStandardRoles(ctx, org.ID))
	role, err := client.StandardRole(ctx, org.ID, roles.AppEditor)
	require.NoError(t, err)
	require.NoError(t, s.service.DB.WithContext(ctx).Create(&app.RoleBinding{OrgID: org.ID, PrincipalType: app.BindingPrincipalAccount,
		PrincipalID: caller.ID, RoleID: role.ID, ScopeKind: permissions.KindApp, ScopeID: target.ID, Source: app.BindingSourceCustomer}).Error)
	own := app.VCSConnection{OrgID: org.ID, GithubInstallID: org.ID, GithubAccountName: "acme"}
	foreign := app.VCSConnection{OrgID: other.ID, GithubInstallID: other.ID, GithubAccountName: "example"}
	require.NoError(t, s.service.DB.WithContext(ctx).Create(&own).Error)
	require.NoError(t, s.service.DB.WithContext(ctx).Create(&foreign).Error)
	gh := vcshelpers.NewMockGithubClient(gomock.NewController(t))
	gh.EXPECT().ListInstallationRepos(gomock.Any(), gomock.Any()).Return([]*github.Repository{{
		Name: github.String("platform"), FullName: github.String("acme/platform"), Private: github.Bool(true),
		DefaultBranch: github.String("main"), HTMLURL: github.String("https://github.com/acme/platform"), Description: github.String("acme-internal"),
	}}, nil)
	svc := *s.vcsService
	svc.ghClient = gh
	router := s.bearerRouter(&svc)
	token := s.service.Seeder.CreateToken(ctx, t, caller, time.Now().Add(time.Hour))
	get := func(path string) (int, string) {
		rr := s.bearerRequest(router, http.MethodGet, path, nil, token.Token, org.ID)
		return rr.Code, rr.Body.String()
	}

	code, body := get("/v1/apps/" + target.Name + "/vcs-connections")
	require.Equal(t, http.StatusOK, code, body)
	var conns []map[string]any
	require.NoError(t, json.Unmarshal([]byte(body), &conns))
	require.Equal(t, []map[string]any{{"id": own.ID, "github_account_name": "acme"}}, conns)

	code, body = get("/v1/apps/" + target.ID + "/vcs-connections/" + own.ID + "/repos")
	require.Equal(t, http.StatusOK, code, body)
	require.JSONEq(t, `{"repositories":[{"name":"platform","full_name":"acme/platform","private":true,"default_branch":"main"}]}`, body)

	code, body = get("/v1/apps/" + target.ID + "/vcs-connections/" + own.ID + "/branches?owner=example&repo=platform")
	require.Equal(t, http.StatusBadRequest, code, body)

	for name, path := range map[string]string{
		"sibling app":        "/v1/apps/" + sibling.ID + "/vcs-connections",
		"foreign connection": "/v1/apps/" + target.ID + "/vcs-connections/" + foreign.ID + "/repos",
		"foreign branches":   "/v1/apps/" + target.ID + "/vcs-connections/" + foreign.ID + "/branches?owner=example&repo=platform",
	} {
		s.Run(name, func() {
			code, body := get(path)
			require.Equal(s.T(), http.StatusNotFound, code, body)
		})
	}
	code, body = get("/v1/vcs/connections")
	require.Equal(t, http.StatusForbidden, code, body)
}

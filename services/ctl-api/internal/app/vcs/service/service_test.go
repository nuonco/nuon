package service

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang/mock/gomock"
	"github.com/google/go-github/v50/github"
	"github.com/stretchr/testify/require"

	"github.com/nuonco/nuon/services/ctl-api/internal"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	vcshelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/vcs/helpers"
	webhooksubscription "github.com/nuonco/nuon/services/ctl-api/internal/app/vcs/signals/webhook_subscription"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/apisurface"
	authmw "github.com/nuonco/nuon/services/ctl-api/internal/middlewares/auth"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/global"
	orgmw "github.com/nuonco/nuon/services/ctl-api/internal/middlewares/org"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/public"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	queueclient "github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/client"
	"github.com/nuonco/nuon/services/ctl-api/tests"
)

func (s *VCSServiceTestSuite) grant(ctx context.Context, caller *app.Account, org *app.Org, ops ...permissions.OperationID) {
	refs := make([]permissions.PermissionRef, 0, len(ops))
	for _, op := range ops {
		refs = append(refs, op.Ref())
	}
	role := app.RoleDefinition{OrgID: org.ID, Title: "Acme VCS capability", Description: "VCS capabilities",
		Permissions: refs, Scopes: []permissions.ResourceKind{permissions.KindOrg}}
	require.NoError(s.T(), s.service.DB.WithContext(ctx).Create(&role).Error)
	require.NoError(s.T(), s.service.DB.WithContext(ctx).Create(&app.RoleBinding{OrgID: org.ID,
		PrincipalType: app.BindingPrincipalAccount, PrincipalID: caller.ID, RoleID: role.ID,
		ScopeKind: permissions.KindOrg, ScopeID: org.ID, Source: app.BindingSourceCustomer}).Error)
}

func (s *VCSServiceTestSuite) bearerRouter(svc *service) *gin.Engine {
	router := tests.NewTestRouter(tests.RouterOptions{L: s.service.L, DB: s.service.DB, AdditionalMiddlewares: []gin.HandlerFunc{
		public.New(public.Params{L: s.service.L, Cfg: &internal.Config{}}).Handler(),
		global.New(s.service.L).Handler(),
		authmw.New(authmw.Params{L: s.service.L, DB: s.service.DB, AcctClient: s.service.AcctClient, MW: s.service.MW}).Handler(),
		orgmw.New(orgmw.Params{L: s.service.L, DB: s.service.DB, AuthzClient: s.service.AuthzClient}).Handler(),
		apisurface.New(apisurface.Params{}).Handler(permissions.APICtl),
	}})
	require.NoError(s.T(), svc.RegisterPublicRoutes(router))
	return router
}

func (s *VCSServiceTestSuite) bearerRequest(router *gin.Engine, method, path string, body any, bearer, orgID string) *httptest.ResponseRecorder {
	data, err := json.Marshal(body)
	require.NoError(s.T(), err)
	req := httptest.NewRequest(method, path, bytes.NewReader(data))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+bearer)
	req.Header.Set("X-Nuon-Org-ID", orgID)
	rr := httptest.NewRecorder()
	router.ServeHTTP(rr, req)
	return rr
}

func (s *VCSServiceTestSuite) TestNativeConnectionCapabilities() {
	for name, route := range map[string]struct {
		method, suffix string
		op             permissions.OperationID
		status         int
	}{
		"list":         {http.MethodGet, "", permissions.VCSConnectionRead, http.StatusOK},
		"read":         {http.MethodGet, "", permissions.VCSConnectionRead, http.StatusOK},
		"status":       {http.MethodGet, "/check-status", permissions.VCSConnectionRead, http.StatusOK},
		"repositories": {http.MethodGet, "/repos", permissions.VCSConnectionRead, http.StatusOK},
		"subscription": {http.MethodGet, "/webhook-subscription", permissions.VCSConnectionRead, http.StatusOK},
		"subscribe":    {http.MethodPost, "/webhook-subscription", permissions.VCSWebhookSubscribe, http.StatusCreated},
		"delete":       {http.MethodDelete, "", permissions.VCSConnectionDelete, http.StatusNoContent},
		"uninstall":    {http.MethodDelete, "?delete_github_app=true", permissions.VCSConnectionDelete, http.StatusNoContent},
	} {
		s.Run(name, func() {
			for scenario, tc := range map[string]struct{ wrongCapability, foreign, readOnly bool }{
				"allowed": {}, "wrong capability": {wrongCapability: true}, "foreign connection": {foreign: true}, "read-only credential": {readOnly: true},
			} {
				s.Run(scenario, func() {
					t := s.T()
					ctx, caller := s.service.Seeder.EnsureAccount(t.Context(), t)
					ctx, org := s.service.Seeder.EnsureOrg(ctx, t)
					_, other := s.service.Seeder.EnsureOrg(ctx, t)
					op := route.op
					if tc.wrongCapability {
						op = permissions.VCSConnectionCreate
					}
					s.grant(ctx, caller, org, op)
					own := app.VCSConnection{OrgID: org.ID, GithubInstallID: org.ID, GithubAccountName: "acme"}
					foreign := app.VCSConnection{OrgID: other.ID, GithubInstallID: "20002", GithubAccountName: "example"}
					require.NoError(t, s.service.DB.WithContext(ctx).Create(&own).Error)
					require.NoError(t, s.service.DB.WithContext(ctx).Create(&foreign).Error)
					sub := app.VCSWebhookSubscription{OrgID: org.ID, VCSConnectionID: own.ID, GithubInstallID: org.ID, WebhookSecret: "acme-secret"}
					require.NoError(t, s.service.DB.WithContext(ctx).Create(&sub).Error)
					if route.method == http.MethodPost {
						_, err := s.service.QueueClient.Create(ctx, &queueclient.CreateQueueRequest{OwnerID: own.ID, OwnerType: "vcs_connections", Namespace: "vcs", Name: "vcs-connection-" + own.ID})
						require.NoError(t, err)
					}
					gh := vcshelpers.NewMockGithubClient(gomock.NewController(t))
					status := route.status
					id := own.ID
					if tc.wrongCapability || (tc.readOnly && route.method != http.MethodGet) {
						status = http.StatusForbidden
					} else if tc.foreign && name != "list" {
						id, status = foreign.ID, http.StatusNotFound
					} else {
						switch name {
						case "status":
							gh.EXPECT().GetInstallation(gomock.Any(), own.GithubInstallID).Return(&github.Installation{}, nil)
						case "repositories":
							gh.EXPECT().ListInstallationRepos(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, conn *app.VCSConnection) ([]*github.Repository, error) {
								require.Equal(t, own.ID, conn.ID)
								return []*github.Repository{{Name: github.String("acme-repo")}}, nil
							})
						case "uninstall":
							gh.EXPECT().DeleteInstallation(gomock.Any(), own.GithubInstallID).Return(nil)
						}
					}
					svc := *s.vcsService
					svc.ghClient = gh
					token := s.service.Seeder.CreateToken(ctx, t, caller, time.Now().Add(time.Hour))
					if tc.readOnly {
						require.NoError(t, s.service.DB.Model(token).Updates(app.Token{TokenType: app.TokenTypeOAuth, Role: string(app.RoleTypeOrgReadOnly)}).Error)
					}
					path := "/v1/vcs/connections/" + id + route.suffix
					if name == "list" {
						path = "/v1/vcs/connections"
					}
					rr := s.bearerRequest(s.bearerRouter(&svc), route.method, path, nil, token.Token, org.ID)
					require.Equal(t, status, rr.Code, rr.Body.String())
					require.NotContains(t, rr.Body.String(), "acme-secret")
					var saved, untouched app.VCSConnection
					require.NoError(t, s.service.DB.Unscoped().Where(app.VCSConnection{ID: own.ID}).Take(&saved).Error)
					require.NoError(t, s.service.DB.Where(app.VCSConnection{ID: foreign.ID}).Take(&untouched).Error)
					require.Equal(t, status == http.StatusNoContent, saved.DeletedAt != 0)
					require.Zero(t, untouched.DeletedAt)
					var signals []app.QueueSignal
					require.NoError(t, s.service.DB.Where(app.QueueSignal{OrgID: &org.ID}).Find(&signals).Error)
					if status == http.StatusCreated {
						require.Len(t, signals, 1)
						require.Equal(t, &webhooksubscription.Signal{VCSConnectionID: own.ID}, signals[0].Signal.Signal)
						require.Equal(t, org.ID, *signals[0].OrgID)
					} else {
						require.Empty(t, signals)
					}
					if status == http.StatusOK {
						require.NotContains(t, rr.Body.String(), foreign.ID)
						switch name {
						case "list", "read":
							require.Contains(t, rr.Body.String(), own.ID)
						case "status":
							require.Contains(t, rr.Body.String(), own.GithubInstallID)
						case "repositories":
							require.Contains(t, rr.Body.String(), "acme-repo")
						case "subscription":
							require.Contains(t, rr.Body.String(), sub.ID)
						}
					}
				})
			}
		})
	}
}

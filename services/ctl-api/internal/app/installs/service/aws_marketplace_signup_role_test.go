package service

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/apisurface"
	authmw "github.com/nuonco/nuon/services/ctl-api/internal/middlewares/auth"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/global"
	orgmw "github.com/nuonco/nuon/services/ctl-api/internal/middlewares/org"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/account"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/roles"
	"github.com/nuonco/nuon/services/ctl-api/tests"
)

func (s *InstallsServiceTestSuite) TestMarketplaceSignupRoleOnlySignsUp() {
	t := s.T()
	s.fakeSeller(&fakeMarketplaceSeller{})
	s.sellApp(s.testApp.ID, s.testAppConfig.ID, nil)
	sibling := s.deps.Seeder.CreateApp(s.ctx, t)
	s.sellApp(sibling.ID, s.deps.Seeder.CreateAppConfig(s.ctx, t, sibling.ID).ID, nil)

	_, principal := s.deps.Seeder.EnsureAccount(s.ctx, t)
	token := s.deps.Seeder.CreateToken(s.ctx, t, principal, time.Now().Add(time.Hour))
	role, err := authz.New(authz.Params{DB: s.deps.DB}).StandardRole(s.ctx, s.testOrg.ID, roles.MarketplaceSignup)
	require.NoError(t, err)
	require.NoError(t, s.deps.DB.WithContext(s.ctx).Create(&app.RoleBinding{
		OrgID: s.testOrg.ID, PrincipalType: app.BindingPrincipalAccount, PrincipalID: principal.ID,
		RoleID: role.ID, ScopeKind: permissions.KindApp, ScopeID: s.testApp.ID, Source: app.BindingSourceCustomer,
	}).Error)

	svc := s.installsService
	router := tests.NewTestRouter(tests.RouterOptions{L: svc.l, DB: svc.db, AdditionalMiddlewares: []gin.HandlerFunc{
		global.New(svc.l).Handler(),
		authmw.New(authmw.Params{L: svc.l, DB: svc.db, MW: svc.mw, AcctClient: account.New(account.Params{DB: svc.db})}).Handler(),
		orgmw.New(orgmw.Params{L: svc.l, DB: svc.db, AuthzClient: authz.New(authz.Params{DB: svc.db})}).Handler(),
		apisurface.New(apisurface.Params{}).Handler(permissions.APICtl),
	}})
	require.NoError(t, svc.RegisterPublicRoutes(router))
	request := func(method, path string, body any) *httptest.ResponseRecorder {
		data, err := json.Marshal(body)
		require.NoError(t, err)
		r := httptest.NewRequest(method, path, bytes.NewReader(data))
		r.Header.Set("Authorization", "Bearer "+token.Token)
		r.Header.Set("X-Nuon-Org-ID", s.testOrg.ID)
		r.Header.Set("Content-Type", "application/json")
		rr := httptest.NewRecorder()
		router.ServeHTTP(rr, r)
		return rr
	}
	signup := map[string]any{"registration_token": launchTestToken, "agreement_id": launchTestAgreement}

	rr := request(http.MethodPost, "/v1/apps/"+s.testApp.ID+"/aws-marketplace/enroll", signup)
	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
	rr = request(http.MethodPost, "/v1/apps/"+s.testApp.ID+"/aws-marketplace/launch", signup)
	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())

	for name, tc := range map[string]struct {
		method, path string
		body         any
	}{
		"list installs":   {http.MethodGet, "/v1/apps/" + s.testApp.ID + "/installs", nil},
		"create install":  {http.MethodPost, "/v1/apps/" + s.testApp.ID + "/installs", map[string]any{"name": "acme"}},
		"other app enrol": {http.MethodPost, "/v1/apps/" + sibling.ID + "/aws-marketplace/enroll", signup},
	} {
		s.Run(name, func() {
			rr := request(tc.method, tc.path, tc.body)
			require.Contains(s.T(), []int{http.StatusForbidden, http.StatusNotFound}, rr.Code, rr.Body.String())
		})
	}
}

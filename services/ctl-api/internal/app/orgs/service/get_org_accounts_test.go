package service

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"
	"go.uber.org/fx"
	"go.uber.org/fx/fxtest"
	"go.uber.org/zap"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/pkg/shortid/domains"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/apisurface"
	authmw "github.com/nuonco/nuon/services/ctl-api/internal/middlewares/auth"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/global"
	orgmw "github.com/nuonco/nuon/services/ctl-api/internal/middlewares/org"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
	"github.com/nuonco/nuon/services/ctl-api/tests"
	"github.com/nuonco/nuon/services/ctl-api/tests/testseed"
)

type GetOrgAccountsTestService struct {
	fx.In
	DB     *gorm.DB `name:"psql"`
	L      *zap.Logger
	Seeder *testseed.Seeder
}

type GetOrgAccountsTestSuite struct {
	tests.BaseDBTestSuite
	app         *fxtest.App
	service     GetOrgAccountsTestService
	orgsService *service
}

func TestGetOrgAccountsSuite(t *testing.T) {
	if os.Getenv("INTEGRATION") != "true" {
		t.Skip("INTEGRATION is not set, skipping")
	}
	suite.Run(t, new(GetOrgAccountsTestSuite))
}

func (s *GetOrgAccountsTestSuite) SetupSuite() {
	s.BaseDBTestSuite.SetupSuite()
	gin.SetMode(gin.TestMode)
	s.app = fxtest.New(s.T(), append(tests.CtlApiFXOptions(s.T()), fx.Provide(New), fx.Populate(&s.service, &s.orgsService))...)
	s.app.RequireStart()
	s.SetDB(s.service.DB)
}

func (s *GetOrgAccountsTestSuite) TearDownSuite() { s.app.RequireStop() }

func (s *GetOrgAccountsTestSuite) TestGetOrgAccounts() {
	for name, tc := range map[string]struct {
		emails   []string
		query    string
		customer bool
		foreign  bool
		role     app.RoleType
		want     []int
	}{
		"empty":                    {},
		"org admins":               {emails: []string{"a@example.com", "b@example.com"}, want: []int{0, 1}},
		"org readers":              {emails: []string{"a@example.com", "b@example.com"}, role: app.RoleTypeOrgReadOnly, want: []int{0, 1}},
		"limit":                    {emails: []string{"a@example.com", "b@example.com", "c@example.com"}, query: "?limit=2", want: []int{0, 1}},
		"offset":                   {emails: []string{"a@example.com", "b@example.com", "c@example.com"}, query: "?offset=1", want: []int{1, 2}},
		"filter before pagination": {emails: []string{"a@nuon.co", "b@example.com", "c@example.com"}, query: "?limit=1", customer: true, want: []int{1}},
		"hide employees":           {emails: []string{"a@example.com", "b@nuon.co"}, customer: true, want: []int{0}},
		"show employees":           {emails: []string{"a@example.com", "b@nuon.co"}, want: []int{0, 1}},
		"other org excluded":       {emails: []string{"a@example.com", "b@example.com"}, foreign: true, want: []int{0}},
	} {
		s.Run(name, func() {
			role := tc.role
			if role == "" {
				role = app.RoleTypeOrgAdmin
			}
			caller := s.service.Seeder.CreateServiceAccount(context.Background(), s.T(), domains.NewAccountID())
			if tc.customer {
				caller.Email = caller.ID + "@example.com"
				require.NoError(s.T(), s.service.DB.Model(caller).Update("email", caller.Email).Error)
			}
			ctx, org := s.service.Seeder.EnsureOrg(cctx.SetAccountContext(context.Background(), caller), s.T())
			require.NoError(s.T(), s.orgsService.authzClient.EnsureStandardRoles(ctx, org.ID))
			definition := app.RoleDefinition{OrgID: org.ID, Title: "Acme member directory", Description: "Member metadata only",
				Permissions: []permissions.PermissionRef{permissions.OrgMembersRead.Ref()}, Scopes: []permissions.ResourceKind{permissions.KindOrg}}
			require.NoError(s.T(), s.service.DB.WithContext(ctx).Create(&definition).Error)
			require.NoError(s.T(), s.service.DB.WithContext(ctx).Create(&app.RoleBinding{OrgID: org.ID,
				PrincipalType: app.BindingPrincipalAccount, PrincipalID: caller.ID, RoleID: definition.ID,
				ScopeKind: permissions.KindOrg, ScopeID: org.ID, Source: app.BindingSourceCustomer}).Error)
			ids := []string{}
			for i, email := range tc.emails {
				_, member := s.service.Seeder.EnsureAccount(context.Background(), s.T())
				require.NoError(s.T(), s.service.DB.Model(member).Update("email", caller.ID+"-"+email).Error)
				memberOrg, memberCtx := org, ctx
				if tc.foreign && i == 1 {
					memberCtx, memberOrg = s.service.Seeder.EnsureOrg(ctx, s.T())
					require.NoError(s.T(), s.orgsService.authzClient.EnsureStandardRoles(memberCtx, memberOrg.ID))
				}
				require.NoError(s.T(), s.orgsService.acctClient.AddOrgRole(memberCtx, memberOrg.ID, member.ID, role))
				ids = append(ids, member.ID)
			}
			token := s.service.Seeder.CreateToken(ctx, s.T(), caller, time.Now().Add(time.Hour))
			router := tests.NewTestRouter(tests.RouterOptions{L: s.service.L, DB: s.service.DB, AdditionalMiddlewares: []gin.HandlerFunc{
				global.New(s.service.L).Handler(),
				authmw.New(authmw.Params{L: s.service.L, DB: s.service.DB, AcctClient: s.orgsService.acctClient, MW: s.orgsService.mw}).Handler(),
				orgmw.New(orgmw.Params{DB: s.service.DB, AuthzClient: s.orgsService.authzClient}).Handler(),
				apisurface.New(apisurface.Params{}).Handler(permissions.APICtl),
			}})
			require.NoError(s.T(), s.orgsService.RegisterPublicRoutes(router))
			req := httptest.NewRequest(http.MethodGet, "/v1/orgs/current/accounts"+tc.query, nil)
			req.Header.Set("Authorization", "Bearer "+token.Token)
			req.Header.Set("X-Nuon-Org-ID", org.ID)
			rr := httptest.NewRecorder()
			router.ServeHTTP(rr, req)
			s.T().Logf("Status: %d, Body: %s", rr.Code, rr.Body.String())
			require.Equal(s.T(), http.StatusOK, rr.Code)
			var response []app.Account
			require.NoError(s.T(), json.Unmarshal(rr.Body.Bytes(), &response))
			require.NotNil(s.T(), response)
			require.Len(s.T(), response, len(tc.want))
			for i, index := range tc.want {
				require.Equal(s.T(), ids[index], response[i].ID)
				require.Len(s.T(), response[i].RoleBindings, 1)
				require.Equal(s.T(), org.ID, response[i].RoleBindings[0].OrgID)
				require.Len(s.T(), response[i].Roles, 1)
				require.Equal(s.T(), role, response[i].Roles[0].RoleType)
				var count int64
				require.NoError(s.T(), s.service.DB.Model(&app.RoleBinding{}).Where(app.RoleBinding{OrgID: org.ID, PrincipalID: response[i].ID}).Count(&count).Error)
				require.EqualValues(s.T(), 1, count)
			}
		})
	}
}

func (s *GetOrgAccountsTestSuite) TestGetOrgAccountsRequiresNativeAuthority() {
	ctx, caller := s.service.Seeder.EnsureAccount(context.Background(), s.T())
	ctx, org := s.service.Seeder.EnsureOrg(ctx, s.T())
	require.NoError(s.T(), s.orgsService.authzClient.CreateOrgRoles(ctx, org.ID))
	require.NoError(s.T(), s.orgsService.authzClient.AddAccountOrgRole(ctx, app.RoleTypeOrgAdmin, org.ID, caller.ID))
	router := tests.NewTestRouter(tests.RouterOptions{L: s.service.L, DB: s.service.DB, TestOrg: org, TestAcc: caller, NativeAuth: true})
	require.NoError(s.T(), s.orgsService.RegisterPublicRoutes(router))
	for _, route := range []string{"accounts", "members"} {
		rr := httptest.NewRecorder()
		router.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, fmt.Sprintf("/v1/orgs/current/%s", route), nil))
		require.Equal(s.T(), http.StatusForbidden, rr.Code, rr.Body.String())
	}
}

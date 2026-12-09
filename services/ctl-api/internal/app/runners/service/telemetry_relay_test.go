package service

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"github.com/nuonco/nuon/services/ctl-api/internal"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/apisurface"
	authmw "github.com/nuonco/nuon/services/ctl-api/internal/middlewares/auth"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/global"
	orgmw "github.com/nuonco/nuon/services/ctl-api/internal/middlewares/org"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/runnerguard"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/telemetrytoken"
	"github.com/nuonco/nuon/services/ctl-api/tests"
)

func TestNewTelemetryRelayEndpoint(t *testing.T) {
	issuer := &telemetrytoken.Issuer{}

	t.Run("disabled", func(t *testing.T) {
		endpoint, err := newTelemetryRelayEndpoint(&internal.Config{}, nil)
		require.NoError(t, err)
		require.Empty(t, endpoint)
	})

	t.Run("configured", func(t *testing.T) {
		endpoint, err := newTelemetryRelayEndpoint(&internal.Config{TelemetryRelayEndpoint: "https://telemetry.example.com/otlp"}, issuer)
		require.NoError(t, err)
		require.Equal(t, "https://telemetry.example.com/otlp", endpoint)
	})

	t.Run("requires issuer", func(t *testing.T) {
		_, err := newTelemetryRelayEndpoint(&internal.Config{TelemetryRelayEndpoint: "https://telemetry.example.com"}, nil)
		require.ErrorContains(t, err, "requires a configured telemetry token issuer")
	})

	for name, endpoint := range map[string]string{
		"http":                  "http://telemetry.example.com",
		"userinfo":              "https://user@telemetry.example.com",
		"query":                 "https://telemetry.example.com?token=value",
		"fragment":              "https://telemetry.example.com#fragment",
		"environment expansion": "https://${TELEMETRY_HOST}",
	} {
		t.Run(name, func(t *testing.T) {
			_, err := newTelemetryRelayEndpoint(&internal.Config{TelemetryRelayEndpoint: endpoint}, issuer)
			require.Error(t, err)
		})
	}
}

func TestNewRejectsInvalidTelemetryRelayConfiguration(t *testing.T) {
	key := telemetryTestRSAKey(t)
	_, err := New(Params{
		Cfg: &internal.Config{
			PublicAPIURL:           "https://ctl.example.com",
			TelemetryJWKS:          telemetryTestJWKS(t, telemetryTestJWK(key, "telemetry-key-1", true)),
			TelemetryRelayEndpoint: "http://telemetry.example.com",
		},
		L: zap.NewNop(),
	})
	require.ErrorContains(t, err, "invalid telemetry relay configuration")
}

func TestCreateTelemetryAccessTokenRequiresAccountWithoutDeploymentRelay(t *testing.T) {
	gin.SetMode(gin.TestMode)
	issuer, _, _ := newTelemetryTestTokenIssuer(t)
	svc := &service{telemetryTokenIssuer: issuer}
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/telemetry/access-token", nil)

	svc.CreateTelemetryAccessToken(ctx)

	require.Len(t, ctx.Errors, 1)
	require.ErrorContains(t, ctx.Errors[0].Err, "get telemetry runner account")
}

func (s *GetRunnerSettingsTestSuite) TestNativeTelemetryTokenAdmission() {
	t := s.T()
	svc := s.service.RunnersService
	ctx := cctx.SetOrgContext(cctx.SetAccountContext(context.Background(), s.testAcc), s.testOrg)
	require.NoError(t, authz.New(authz.Params{DB: s.service.DB}).EnsureStandardRoles(ctx, s.testOrg.ID))
	a := s.service.Seeder.CreateApp(ctx, t)
	s.service.Seeder.CreateAppConfig(ctx, t, a.ID)
	install := s.service.Seeder.CreateInstall(ctx, t, a)
	require.NoError(t, s.service.DB.Model(s.testOrg).Updates(map[string]any{
		"telemetry_enabled": true, "telemetry_relay_endpoint": "https://telemetry.example.com",
	}).Error)
	require.NoError(t, s.service.DB.Model(s.testRunnerGrp).Updates(app.RunnerGroup{
		Type: app.RunnerGroupTypeInstall, OwnerType: "installs", OwnerID: install.ID,
	}).Error)
	root, err := svc.acctClient.EnsureRunner(ctx, s.testRunner.ID)
	require.NoError(t, err)
	rootToken := s.service.Seeder.CreateToken(ctx, t, root, time.Now().Add(time.Hour)).Token
	previousIssuer := svc.telemetryTokenIssuer
	issuer, key, _ := newTelemetryTestTokenIssuer(t)
	svc.telemetryTokenIssuer = issuer
	t.Cleanup(func() { svc.telemetryTokenIssuer = previousIssuer })
	guard := runnerguard.New(runnerguard.Params{DB: s.service.DB})
	router := tests.NewTestRouter(tests.RouterOptions{L: s.service.L, DB: s.service.DB, AdditionalMiddlewares: []gin.HandlerFunc{
		global.New(s.service.L).Handler(),
		authmw.New(authmw.Params{L: s.service.L, DB: s.service.DB, AcctClient: svc.acctClient, MW: svc.mw}).Handler(),
		orgmw.New(orgmw.Params{DB: s.service.DB, AuthzClient: authz.New(authz.Params{DB: s.service.DB})}).Handler(),
		apisurface.New(apisurface.Params{}).Handler(permissions.APIRunner),
		guard.JobHandler(), guard.InstallHandler(),
	}})
	require.NoError(t, svc.RegisterRunnerRoutes(router))
	request := func(endpoint string, status int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "/v1/telemetry/access-token?relay_endpoint="+endpoint, nil)
		req.Header.Set("Authorization", "Bearer "+rootToken)
		req.Header.Set("X-Nuon-Org-ID", s.testOrg.ID)
		rr := httptest.NewRecorder()
		router.ServeHTTP(rr, req)
		require.Equal(t, status, rr.Code, "%s", rr.Body.String())
		if status != http.StatusOK {
			require.NotContains(t, rr.Body.String(), "access_token")
		}
		return rr
	}
	rr := request("https://telemetry.example.com", http.StatusOK)
	var response telemetrytoken.AccessTokenResponse
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &response))
	claims := jwt.MapClaims{}
	_, err = jwt.ParseWithClaims(response.AccessToken, claims, func(*jwt.Token) (any, error) { return &key.PublicKey, nil },
		jwt.WithValidMethods([]string{"RS256"}), jwt.WithAudience("https://telemetry.example.com"))
	require.NoError(t, err)
	require.Equal(t, s.testOrg.ID, claims["nuon_org_id"])
	require.Equal(t, install.ID, claims["nuon_install_id"])
	require.Equal(t, s.testRunner.ID, claims["nuon_runner_id"])
	request("https://stale.example.com", http.StatusConflict)
	require.NoError(t, s.service.DB.Model(s.testOrg).Update("telemetry_enabled", false).Error)
	request("https://telemetry.example.com", http.StatusForbidden)
	require.NoError(t, s.service.DB.Model(s.testOrg).Update("telemetry_enabled", true).Error)
	require.NoError(t, s.service.DB.Where(app.RoleBinding{PrincipalID: root.ID, ScopeKind: permissions.KindRunner}).Delete(&app.RoleBinding{}).Error)
	request("https://telemetry.example.com", http.StatusNotFound)
}

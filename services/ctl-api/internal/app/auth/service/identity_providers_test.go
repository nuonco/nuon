package service

import (
	"testing"

	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"github.com/nuonco/nuon/pkg/shortid/domains"
	"github.com/nuonco/nuon/services/ctl-api/internal"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/auth/providers"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/roles"
)

func testService(cfg *internal.Config) *service {
	return &service{cfg: cfg, l: zap.NewNop()}
}

func oidcConfig() *internal.Config {
	return &internal.Config{
		NuonAuthProviderType: string(app.ProviderTypeOIDC),
		NuonAuthClientID:     "client-id",
		NuonAuthClientSecret: "client-secret",
		NuonAuthIssuerURL:    "https://acme.auth0.com",
		NuonAuthRedirectURL:  "https://auth.example.com/auth",
	}
}

func TestEnvIdentityProviderID(t *testing.T) {
	require.Equal(t, "default-oidc", app.EnvIdentityProviderID(app.ProviderTypeOIDC))
	require.True(t, app.IsEnvIdentityProviderID("default-oidc"))
	require.True(t, app.IsEnvIdentityProviderID("default-github"))
	require.False(t, app.IsEnvIdentityProviderID("idp_abc123"))
}

func TestGetDefaultIdentityProvider(t *testing.T) {
	t.Run("oidc", func(t *testing.T) {
		ip, err := testService(oidcConfig()).getDefaultIdentityProvider()
		require.NoError(t, err)
		require.Equal(t, app.ProviderTypeOIDC, ip.ProviderType)
		require.Equal(t, "default-oidc", ip.ID)
		require.True(t, ip.Enabled)

		cfg, err := ip.GetOpenIDConfig()
		require.NoError(t, err)
		require.Equal(t, "https://acme.auth0.com", cfg.IssuerURL)
	})

	t.Run("name comes from config", func(t *testing.T) {
		cfg := oidcConfig()
		cfg.NuonAuthProviderName = "Acme SSO"

		ip, err := testService(cfg).getDefaultIdentityProvider()
		require.NoError(t, err)
		require.Equal(t, "Acme SSO", ip.Name)
		require.Equal(t, app.ProviderTypeOIDC, ip.ProviderType)
	})

	t.Run("unset type", func(t *testing.T) {
		_, err := testService(&internal.Config{}).getDefaultIdentityProvider()
		require.Error(t, err)
	})

	t.Run("unknown type", func(t *testing.T) {
		cfg := oidcConfig()
		cfg.NuonAuthProviderType = "saml"

		_, err := testService(cfg).getDefaultIdentityProvider()
		require.Error(t, err)
	})
}

func TestProviderDisplayName(t *testing.T) {
	testCases := []struct {
		name     string
		provider *app.IdentityProvider
		expected string
	}{
		{
			name:     "explicit name wins",
			provider: &app.IdentityProvider{ProviderType: app.ProviderTypeOIDC, Name: "Acme SSO"},
			expected: "Acme SSO",
		},
		{
			name:     "unnamed oidc falls back",
			provider: &app.IdentityProvider{ProviderType: app.ProviderTypeOIDC},
			expected: "Single Sign-On",
		},
		{
			name:     "google",
			provider: &app.IdentityProvider{ProviderType: app.ProviderTypeGoogle},
			expected: "Google",
		},
		{
			name:     "github",
			provider: &app.IdentityProvider{ProviderType: app.ProviderTypeGitHub},
			expected: "GitHub",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.expected, providerDisplayName(tc.provider))
		})
	}
}

func TestProviderHint(t *testing.T) {
	oidcWithIssuer := func(issuer string) *app.IdentityProvider {
		ip := &app.IdentityProvider{}
		require.NoError(t, ip.SetOpenIDConfig(&providers.OpenIDConfig{IssuerURL: issuer}))
		return ip
	}

	require.Equal(t, "acme.auth0.com", providerHint(oidcWithIssuer("https://acme.auth0.com")))
	require.Equal(t, "login.microsoftonline.com",
		providerHint(oidcWithIssuer("https://login.microsoftonline.com/00000000-0000-0000-0000-000000000000/v2.0")))

	// the sign-in page is unauthenticated, so a broken issuer must degrade rather than error
	require.Empty(t, providerHint(oidcWithIssuer("://not a url")))
	require.Empty(t, providerHint(oidcWithIssuer("")))
	require.Empty(t, providerHint(&app.IdentityProvider{ProviderType: app.ProviderTypeGoogle}))
	require.Empty(t, providerHint(&app.IdentityProvider{ProviderType: app.ProviderTypeOIDC}))
}

func TestAllowAllUsers(t *testing.T) {
	enabled, disabled := true, false

	testCases := []struct {
		name     string
		global   bool
		provider *bool
		expected bool
	}{
		{name: "unset inherits the deployment-wide flag", global: true, provider: nil, expected: true},
		{name: "unset inherits a disabled deployment-wide flag", global: false, provider: nil, expected: false},
		{name: "provider opens up a closed deployment", global: false, provider: &enabled, expected: true},
		{name: "provider stays invite-only in an open deployment", global: true, provider: &disabled, expected: false},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := oidcConfig()
			cfg.NuonAuthAllowAllUsers = tc.global

			allowed := testService(cfg).allowAllUsers(&app.IdentityProvider{AllowAllUsers: tc.provider})
			require.Equal(t, tc.expected, allowed)
		})
	}
}

func TestSelfSignupConfig(t *testing.T) {
	for name, tc := range map[string]struct {
		cfg         internal.Config
		wantEnabled bool
		want        internal.SelfSignupConfig
		wantErr     bool
	}{
		"disabled when unset": {
			cfg:         internal.Config{},
			wantEnabled: false,
		},
		"disabled when only default role is set": {
			cfg:         internal.Config{NuonAuthSelfSignupRole: "org_reader"},
			wantEnabled: false,
		},
		"rejects disallowed role even when disabled": {
			cfg:     internal.Config{NuonAuthSelfSignupRole: "org_admin"},
			wantErr: true,
		},
		"rejects org without domains": {
			cfg:     internal.Config{NuonAuthSelfSignupOrgID: "org123"},
			wantErr: true,
		},
		"rejects domains without org": {
			cfg:     internal.Config{NuonAuthSelfSignupDomains: []string{"acme.com"}},
			wantErr: true,
		},
		"rejects malformed domain with at sign": {
			cfg: internal.Config{
				NuonAuthSelfSignupOrgID:   "org123",
				NuonAuthSelfSignupDomains: []string{"@acme.com"},
			},
			wantErr: true,
		},
		"rejects domain without dot": {
			cfg: internal.Config{
				NuonAuthSelfSignupOrgID:   "org123",
				NuonAuthSelfSignupDomains: []string{"acme"},
			},
			wantErr: true,
		},
		"rejects workload role": {
			cfg: internal.Config{
				NuonAuthSelfSignupOrgID:   "org123",
				NuonAuthSelfSignupDomains: []string{"acme.com"},
				NuonAuthSelfSignupRole:    "runner",
			},
			wantErr: true,
		},
		"defaults role to org_reader and normalizes domains": {
			cfg: internal.Config{
				NuonAuthSelfSignupOrgID:   " org123 ",
				NuonAuthSelfSignupDomains: []string{"", " ACME.COM ", "acme.io", "acme.com"},
			},
			wantEnabled: true,
			want: internal.SelfSignupConfig{
				OrgID:   "org123",
				Domains: []string{"acme.com", "acme.io"},
				Role:    roles.OrgReader,
			},
		},
		"accepts domains inside the login allowlist": {
			cfg: internal.Config{
				NuonAuthAllowedDomains:    []string{" ACME.com ", "nuon.co"},
				NuonAuthSelfSignupOrgID:   "org123",
				NuonAuthSelfSignupDomains: []string{"acme.com"},
			},
			wantEnabled: true,
			want:        internal.SelfSignupConfig{OrgID: "org123", Domains: []string{"acme.com"}, Role: roles.OrgReader},
		},
		"treats a blank login allowlist as open": {
			cfg: internal.Config{
				NuonAuthAllowedDomains:    []string{""},
				NuonAuthSelfSignupOrgID:   "org123",
				NuonAuthSelfSignupDomains: []string{"acme.com"},
			},
			wantEnabled: true,
			want:        internal.SelfSignupConfig{OrgID: "org123", Domains: []string{"acme.com"}, Role: roles.OrgReader},
		},
		"rejects any domain the login allowlist blocks": {
			cfg: internal.Config{
				NuonAuthAllowedDomains:    []string{"acme.com", "nuon.co"},
				NuonAuthSelfSignupOrgID:   "org123",
				NuonAuthSelfSignupDomains: []string{"acme.com", "acme.io"},
			},
			wantErr: true,
		},
		"accepts explicit configurable standard role": {
			cfg: internal.Config{
				NuonAuthSelfSignupOrgID:   "org123",
				NuonAuthSelfSignupDomains: []string{"acme.com"},
				NuonAuthSelfSignupRole:    "org_editor",
			},
			wantEnabled: true,
			want: internal.SelfSignupConfig{
				OrgID:   "org123",
				Domains: []string{"acme.com"},
				Role:    roles.OrgEditor,
			},
		},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := tc.cfg.SelfSignupConfig()
			if tc.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.wantEnabled, got.Enabled())
			require.Equal(t, tc.want, got)
		})
	}
}

func TestSelfSignupEligibility(t *testing.T) {
	for name, tc := range map[string]struct {
		provider           app.ProviderType
		email, hd          string
		verified, disabled bool
		synced             bool
		want               bool
	}{
		"disabled":           {provider: app.ProviderTypeOIDC, email: "a@acme.com", verified: true, disabled: true},
		"verified OIDC":      {provider: app.ProviderTypeOIDC, email: "a@acme.com", verified: true, want: true},
		"unverified OIDC":    {provider: app.ProviderTypeOIDC, email: "a@acme.com"},
		"synced provider":    {provider: app.ProviderTypeOIDC, email: "a@acme.com", verified: true, synced: true},
		"workspace alias":    {provider: app.ProviderTypeGoogle, email: "a@ACME.IO", hd: "acme.com", verified: true, want: true},
		"unverified Google":  {provider: app.ProviderTypeGoogle, email: "a@acme.com", hd: "acme.com"},
		"personal Google":    {provider: app.ProviderTypeGoogle, email: "a@acme.com", verified: true},
		"foreign workspace":  {provider: app.ProviderTypeGoogle, email: "a@acme.com", hd: "example.com", verified: true},
		"unlisted subdomain": {provider: app.ProviderTypeGoogle, email: "a@sub.acme.com", hd: "acme.com", verified: true},
		"GitHub":             {provider: app.ProviderTypeGitHub, email: "a@acme.com", verified: true},
	} {
		t.Run(name, func(t *testing.T) {
			s := testService(&internal.Config{})
			if !tc.disabled {
				s.selfSignup = internal.SelfSignupConfig{OrgID: "org_one", Domains: []string{"acme.com", "acme.io"}, Role: roles.OrgReader}
			}
			ip := &app.IdentityProvider{ID: app.EnvIdentityProviderID(tc.provider), ProviderType: tc.provider}
			if tc.synced {
				ip.ID = domains.NewIdentityProviderID()
			}
			user := &providers.UserInfo{Email: tc.email, EmailVerified: tc.verified, RawClaims: map[string]any{"hd": tc.hd}}
			require.Equal(t, tc.want, s.isSelfSignupEligible(ip, user))
		})
	}
}

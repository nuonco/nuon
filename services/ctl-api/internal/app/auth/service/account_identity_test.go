package service

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/go-playground/validator/v10"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"
	"go.uber.org/fx"
	"go.uber.org/fx/fxtest"
	"go.uber.org/zap"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/pkg/shortid/domains"
	"github.com/nuonco/nuon/services/ctl-api/internal"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/account"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/auth/providers"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/roles"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
	"github.com/nuonco/nuon/services/ctl-api/tests"
	"github.com/nuonco/nuon/services/ctl-api/tests/testseed"
)

type AccountIdentityTestService struct {
	fx.In
	DB          *gorm.DB `name:"psql"`
	CHDB        *gorm.DB `name:"ch"`
	V           *validator.Validate
	L           *zap.Logger
	Cfg         *internal.Config
	AuthService *service
	Seeder      *testseed.Seeder
}

type AccountIdentityTestSuite struct {
	tests.BaseDBTestSuite
	app     *fxtest.App
	service AccountIdentityTestService
}

func TestAccountIdentitySuite(t *testing.T) {
	if os.Getenv("INTEGRATION") != "true" {
		t.Skip("INTEGRATION is not set, skipping")
		return
	}
	suite.Run(t, new(AccountIdentityTestSuite))
}

func (s *AccountIdentityTestSuite) SetupSuite() {
	s.BaseDBTestSuite.SetupSuite()

	options := append(
		tests.CtlApiFXOptions(s.T()),
		fx.Provide(New),
		fx.Populate(&s.service),
	)

	s.app = fxtest.New(s.T(), options...)
	s.app.RequireStart()
	s.SetDB(s.service.DB)
}

func (s *AccountIdentityTestSuite) TearDownSuite() {
	s.app.RequireStop()
}

func (s *AccountIdentityTestSuite) seedAccount(ctx context.Context, email string) *app.Account {
	acct := &app.Account{
		ID:          domains.NewAccountID(),
		Subject:     domains.NewAccountID(),
		Email:       email,
		AccountType: app.AccountTypeAuth,
	}
	require.NoError(s.T(), s.service.DB.WithContext(ctx).Create(acct).Error)
	return acct
}

func (s *AccountIdentityTestSuite) seedOIDCProvider(ctx context.Context, name, issuerURL string) *app.IdentityProvider {
	ip := &app.IdentityProvider{
		ID:      domains.NewIdentityProviderID(),
		Enabled: true,
	}
	require.NoError(s.T(), ip.SetOpenIDConfig(&providers.OpenIDConfig{
		BaseConfig: providers.BaseConfig{
			ClientID:     name + "-client-id",
			ClientSecret: name + "-client-secret",
			RedirectURL:  s.service.Cfg.NuonAuthRedirectURL,
		},
		IssuerURL: issuerURL,
	}))
	ip.Name = name
	require.NoError(s.T(), s.service.DB.WithContext(ctx).Create(ip).Error)
	// other suites in this package assert on the provider list, so don't leak an enabled provider
	s.T().Cleanup(func() {
		require.NoError(s.T(), s.service.DB.Unscoped().Delete(ip).Error)
	})
	return ip
}

func (s *AccountIdentityTestSuite) identitiesFor(ctx context.Context, accountID string) []app.AccountIdentity {
	var identities []app.AccountIdentity
	require.NoError(s.T(), s.service.DB.WithContext(ctx).
		Where(&app.AccountIdentity{AccountID: accountID}).
		Find(&identities).Error)
	return identities
}

// Before identities were keyed on identity_provider_id, a user with an existing OIDC identity who
// signed in through a second OIDC provider hit the (account_id, provider_type) unique index and got
// a 500 at login.
func (s *AccountIdentityTestSuite) TestOneAccountCanHoldTwoIdentitiesOfTheSameProviderType() {
	ctx := context.Background()

	email := fmt.Sprintf("%s@test.nuon.co", domains.NewAccountID())
	acct := s.seedAccount(ctx, email)

	first := s.seedOIDCProvider(ctx, "first", "https://first.example.com")
	second := s.seedOIDCProvider(ctx, "second", "https://second.example.com")

	_, err := s.service.AuthService.linkIdentityToAccount(ctx, acct, first, &providers.UserInfo{
		Subject: "first|subject",
		Email:   email,
	})
	require.NoError(s.T(), err)

	_, err = s.service.AuthService.linkIdentityToAccount(ctx, acct, second, &providers.UserInfo{
		Subject: "second|subject",
		Email:   email,
	})
	require.NoError(s.T(), err)

	identities := s.identitiesFor(ctx, acct.ID)
	require.Len(s.T(), identities, 2)

	providerIDs := map[string]bool{}
	for _, identity := range identities {
		providerIDs[identity.IdentityProviderID] = true
		require.Equal(s.T(), app.ProviderTypeOIDC, identity.ProviderType)
	}
	require.True(s.T(), providerIDs[first.ID])
	require.True(s.T(), providerIDs[second.ID])
}

// Two providers of one type can mint the same sub. Keyed on provider_type alone, the second one
// would have authenticated into the first one's account.
func (s *AccountIdentityTestSuite) TestSameSubFromTwoProvidersResolvesToDifferentAccounts() {
	ctx := context.Background()

	firstEmail := fmt.Sprintf("%s@test.nuon.co", domains.NewAccountID())
	secondEmail := fmt.Sprintf("%s@test.nuon.co", domains.NewAccountID())
	firstAcct := s.seedAccount(ctx, firstEmail)
	secondAcct := s.seedAccount(ctx, secondEmail)

	first := s.seedOIDCProvider(ctx, "collide-first", "https://first.example.com")
	second := s.seedOIDCProvider(ctx, "collide-second", "https://second.example.com")

	const sharedSub = "shared|subject"

	_, err := s.service.AuthService.linkIdentityToAccount(ctx, firstAcct, first, &providers.UserInfo{
		Subject: sharedSub,
		Email:   firstEmail,
	})
	require.NoError(s.T(), err)

	_, err = s.service.AuthService.linkIdentityToAccount(ctx, secondAcct, second, &providers.UserInfo{
		Subject: sharedSub,
		Email:   secondEmail,
	})
	require.NoError(s.T(), err)

	resolved, err := s.service.AuthService.resolveAccount(ctx, second, &providers.UserInfo{
		Subject: sharedSub,
		Email:   secondEmail,
	})
	require.NoError(s.T(), err)
	require.Equal(s.T(), secondAcct.ID, resolved.ID)
}

// The point of the per-provider override: with a deployment-wide flag alone, a contractor IdP
// could not be invite-only while the staff IdP allowed self-signup.
func (s *AccountIdentityTestSuite) TestInviteOnlyProviderRejectsUnknownUsers() {
	ctx := context.Background()
	inviteOnly := false

	provider := s.seedOIDCProvider(ctx, "invite-only", "https://invite-only.example.com")
	provider.AllowAllUsers = &inviteOnly
	require.NoError(s.T(), s.service.DB.WithContext(ctx).Save(provider).Error)

	stranger := &providers.UserInfo{
		Subject: "invite-only|stranger",
		Email:   fmt.Sprintf("%s@test.nuon.co", domains.NewAccountID()),
	}

	_, err := s.service.AuthService.resolveAccount(ctx, provider, stranger)
	require.ErrorIs(s.T(), err, ErrAccountNotAuthorized)

	var count int64
	require.NoError(s.T(), s.service.DB.WithContext(ctx).
		Model(&app.Account{}).
		Where(&app.Account{Email: stranger.Email}).
		Count(&count).Error)
	require.Zero(s.T(), count, "an invite-only provider must not create an account")
}

// The same stranger on a provider that inherits an open deployment does get an account, so the
// rejection above is the override doing its job rather than something else failing.
func (s *AccountIdentityTestSuite) TestOpenProviderAdmitsUnknownUsers() {
	ctx := context.Background()
	if !s.service.Cfg.NuonAuthAllowAllUsers {
		s.T().Skip("deployment is invite-only; nothing to inherit")
	}

	provider := s.seedOIDCProvider(ctx, "open", "https://open.example.com")
	require.Nil(s.T(), provider.AllowAllUsers, "should inherit the deployment-wide flag")

	stranger := &providers.UserInfo{
		Subject: "open|stranger",
		Email:   fmt.Sprintf("%s@test.nuon.co", domains.NewAccountID()),
	}

	account, err := s.service.AuthService.resolveAccount(ctx, provider, stranger)
	require.NoError(s.T(), err)
	require.Equal(s.T(), stranger.Email, account.Email)
}

func (s *AccountIdentityTestSuite) signupService(orgID string) (*service, *app.IdentityProvider, *providers.UserInfo) {
	t := s.T()
	cfg := s.service.Cfg
	original := *cfg
	t.Cleanup(func() { *cfg = original })
	cfg.NuonAuthProviderType = string(app.ProviderTypeOIDC)
	cfg.NuonAuthIssuerURL = "https://signup.example.com"
	cfg.NuonAuthAllowAllUsers = false
	cfg.DisableAccountSignup = false
	cfg.AppURL = "https://app.example.com"
	cfg.NuonAuthAllowedDomains = []string{"acme.com"}
	cfg.NuonAuthSelfSignupOrgID = orgID
	cfg.NuonAuthSelfSignupDomains = []string{"acme.com"}
	cfg.NuonAuthSelfSignupRole = string(roles.OrgEditor)

	svc := *s.service.AuthService
	svc.allowedDomains = cfg.AllowedLoginDomains()
	var err error
	svc.selfSignup, err = cfg.SelfSignupConfig()
	require.NoError(t, err)
	ip, err := svc.getDefaultIdentityProvider()
	require.NoError(t, err)
	id := domains.NewAccountID()
	return &svc, ip, &providers.UserInfo{Subject: id, Email: id + "@acme.com", EmailVerified: true}
}

func (s *AccountIdentityTestSuite) signupOrg() (context.Context, *app.Account, *app.Org) {
	t := s.T()
	ctx, admin := s.service.Seeder.EnsureAccount(context.Background(), t)
	ctx, org := s.service.Seeder.EnsureOrg(ctx, t)
	require.NoError(t, authz.New(authz.Params{DB: s.service.DB}).EnsureStandardRoles(ctx, org.ID))
	require.NoError(t, s.service.AuthService.acctClient.AddOrgRole(ctx, org.ID, admin.ID, app.RoleTypeOrgAdmin))
	return ctx, admin, org
}

func (s *AccountIdentityTestSuite) bindingsFor(accountID string) []app.RoleBinding {
	var bindings []app.RoleBinding
	require.NoError(s.T(), s.service.DB.Where(app.RoleBinding{PrincipalID: accountID}).Find(&bindings).Error)
	return bindings
}

func (s *AccountIdentityTestSuite) TestSignupOfferGrantsRoleOnlyWhenAccepted() {
	t := s.T()
	ctx, _, org := s.signupOrg()
	svc, ip, user := s.signupService(org.ID)
	editor, err := authz.New(authz.Params{DB: svc.db}).StandardRole(ctx, org.ID, roles.OrgEditor)
	require.NoError(t, err)

	acct, err := svc.resolveAccount(context.Background(), ip, user)
	require.NoError(t, err)
	require.Empty(t, s.bindingsFor(acct.ID))
	offers, err := svc.acctClient.ListSignupOffers(ctx, acct)
	require.NoError(t, err)
	require.Len(t, offers, 1)
	require.Equal(t, org.ID, offers[0].OrgID)
	require.Equal(t, roles.OrgEditor, offers[0].Roles[0].Key)
	joinURL, err := svc.signupJoinURL(ctx, acct, "https://auth.example.com/oauth/finish?rid=1")
	require.NoError(t, err)
	require.Equal(t, "https://app.example.com/join?url=https%3A%2F%2Fauth.example.com%2Foauth%2Ffinish%3Frid%3D1", joinURL)

	stranger := s.seedAccount(ctx, domains.NewAccountID()+"@acme.com")
	_, err = svc.acctClient.AcceptSignupOffer(ctx, offers[0].ID, stranger)
	require.ErrorIs(t, err, gorm.ErrRecordNotFound)
	require.Empty(t, s.bindingsFor(stranger.ID))

	self := cctx.SetAccountContext(context.Background(), acct)
	for range 2 {
		_, err = svc.acctClient.AcceptSignupOffer(self, offers[0].ID, acct)
		require.NoError(t, err)
		bindings := s.bindingsFor(acct.ID)
		require.Len(t, bindings, 1)
		require.Equal(t, editor.ID, bindings[0].RoleID)
		require.Equal(t, permissions.KindOrg, bindings[0].ScopeKind)
		require.Equal(t, org.ID, bindings[0].ScopeID)
	}
	var event app.AccessAuditEvent
	require.NoError(t, svc.db.Where(app.AccessAuditEvent{OrgID: org.ID, AccountID: acct.ID, Source: "self_signup"}).Take(&event).Error)
	require.Equal(t, acct.ID, event.ActorAccountID)

	require.NoError(t, svc.acctClient.RemoveOrgAccess(ctx, org.ID, acct.ID, false))
	again, err := svc.resolveAccount(context.Background(), ip, user)
	require.NoError(t, err)
	require.Equal(t, acct.ID, again.ID)
	offers, err = svc.acctClient.ListSignupOffers(ctx, again)
	require.NoError(t, err)
	require.Empty(t, offers)
	var accepted app.OrgSignupOffer
	require.NoError(t, svc.db.Where(app.OrgSignupOffer{AccountID: acct.ID}).Take(&accepted).Error)
	_, err = svc.acctClient.AcceptSignupOffer(self, accepted.ID, acct)
	require.NoError(t, err)
	require.Empty(t, s.bindingsFor(acct.ID), "a removed member must not rejoin through a used offer")
}

func (s *AccountIdentityTestSuite) TestSignupOfferCloses() {
	for name, tc := range map[string]struct {
		change func(context.Context, *service, *app.Org, *app.Account)
	}{
		"invite created then revoked": {func(ctx context.Context, svc *service, org *app.Org, acct *app.Account) {
			invite := &app.OrgInvite{OrgID: org.ID, Email: strings.ToUpper(acct.Email), Status: app.OrgInviteStatusPending, RoleType: app.RoleTypeOrgReadOnly}
			require.NoError(s.T(), svc.acctClient.CreateOrgInvite(cctx.SetOrgIDContext(ctx, org.ID), invite))
			_, err := svc.acctClient.RevokeOrgInvite(ctx, org.ID, invite.ID)
			require.NoError(s.T(), err)
		}},
		"access added then removed": {func(ctx context.Context, svc *service, org *app.Org, acct *app.Account) {
			require.NoError(s.T(), svc.acctClient.AddOrgRole(ctx, org.ID, acct.ID, app.RoleTypeOrgReadOnly))
			require.NoError(s.T(), svc.acctClient.RemoveOrgAccess(ctx, org.ID, acct.ID, false))
		}},
		"self-signup turned off": {func(_ context.Context, svc *service, _ *app.Org, _ *app.Account) {
			svc.cfg.NuonAuthSelfSignupOrgID, svc.cfg.NuonAuthSelfSignupDomains = "", nil
		}},
		"domain dropped": {func(_ context.Context, svc *service, _ *app.Org, _ *app.Account) {
			svc.cfg.NuonAuthAllowedDomains = nil
			svc.cfg.NuonAuthSelfSignupDomains = []string{"example.com"}
		}},
		"provider replaced": {func(_ context.Context, svc *service, _ *app.Org, _ *app.Account) {
			svc.cfg.NuonAuthProviderType = string(app.ProviderTypeGoogle)
		}},
	} {
		s.Run(name, func() {
			t := s.T()
			ctx, _, org := s.signupOrg()
			svc, ip, user := s.signupService(org.ID)
			acct, err := svc.resolveAccount(context.Background(), ip, user)
			require.NoError(t, err)
			offers, err := svc.acctClient.ListSignupOffers(ctx, acct)
			require.NoError(t, err)
			require.Len(t, offers, 1)

			tc.change(ctx, svc, org, acct)

			left, err := svc.acctClient.ListSignupOffers(ctx, acct)
			require.NoError(t, err)
			require.Empty(t, left)
			_, err = svc.acctClient.AcceptSignupOffer(cctx.SetAccountContext(context.Background(), acct), offers[0].ID, acct)
			var accessErr account.AccessError
			require.ErrorAs(t, err, &accessErr)
			require.Equal(t, http.StatusConflict, accessErr.Status)
			require.Empty(t, s.bindingsFor(acct.ID))
		})
	}
}

func (s *AccountIdentityTestSuite) TestPendingInviteReplacesSignupOffer() {
	for name, sameOrg := range map[string]bool{"same org": true, "different org": false} {
		s.Run(name, func() {
			t := s.T()
			ctx, admin, org := s.signupOrg()
			svc, ip, user := s.signupService(org.ID)
			invitingOrg := org
			if !sameOrg {
				invitingOrg = s.service.Seeder.CreateOrg(ctx, t)
			}
			invite := &app.OrgInvite{OrgID: invitingOrg.ID, CreatedByID: admin.ID, Email: user.Email, Status: app.OrgInviteStatusPending}
			require.NoError(t, svc.db.Create(invite).Error)
			require.NoError(t, svc.db.Model(invite).UpdateColumn("email", strings.ToUpper(user.Email)).Error)

			acct, err := svc.resolveAccount(context.Background(), ip, user)
			require.NoError(t, err)
			offers, err := svc.acctClient.ListSignupOffers(ctx, acct)
			require.NoError(t, err)
			require.Equal(t, sameOrg, len(offers) == 0)
			joinURL, err := svc.signupJoinURL(ctx, acct, "")
			require.NoError(t, err)
			require.Empty(t, joinURL, "an invited user is not sent to the join screen")
		})
	}
}

func (s *AccountIdentityTestSuite) TestSignupDisabledCreatesNothing() {
	t := s.T()
	_, _, org := s.signupOrg()
	svc, ip, user := s.signupService(org.ID)
	svc.cfg.DisableAccountSignup = true
	_, err := svc.resolveAccount(context.Background(), ip, user)
	require.ErrorIs(t, err, ErrAccountSignupDisabled)
	require.ErrorIs(t, svc.db.Unscoped().Where(app.Account{Email: user.Email}).Take(&app.Account{}).Error, gorm.ErrRecordNotFound)
}

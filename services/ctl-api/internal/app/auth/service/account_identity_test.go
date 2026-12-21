package service

import (
	"context"
	"fmt"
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
	svc := *s.service.AuthService
	cfg := *svc.cfg
	cfg.NuonAuthAllowAllUsers = false
	cfg.DisableAccountSignup = false
	svc.cfg = &cfg
	svc.allowedDomains = []string{"acme.com"}
	svc.selfSignup = internal.SelfSignupConfig{OrgID: orgID, Domains: svc.allowedDomains, Role: roles.OrgEditor}
	id := domains.NewAccountID()
	ip := s.seedOIDCProvider(context.Background(), "signup", "https://signup.example.com")
	return &svc, ip, &providers.UserInfo{Subject: id, Email: id + "@acme.com", EmailVerified: true}
}

func (s *AccountIdentityTestSuite) TestSelfSignupGrantsConfiguredRoleOnlyOnce() {
	t := s.T()
	ctx, admin := s.service.Seeder.EnsureAccount(context.Background(), t)
	ctx, org := s.service.Seeder.EnsureOrg(ctx, t)
	svc, ip, user := s.signupService(org.ID)
	auth := authz.New(authz.Params{DB: svc.db})
	require.NoError(t, auth.EnsureStandardRoles(ctx, org.ID))
	require.NoError(t, svc.acctClient.AddOrgRole(ctx, org.ID, admin.ID, app.RoleTypeOrgAdmin))
	editor, err := auth.StandardRole(ctx, org.ID, roles.OrgEditor)
	require.NoError(t, err)
	other := s.service.Seeder.CreateOrg(ctx, t)
	require.NoError(t, svc.db.Create(&app.OrgInvite{OrgID: other.ID, CreatedByID: admin.ID, Email: user.Email, Status: app.OrgInviteStatusPending}).Error)

	acct, err := svc.resolveAccount(context.Background(), ip, user)
	require.NoError(t, err)
	var bindings []app.RoleBinding
	require.NoError(t, svc.db.Where(app.RoleBinding{PrincipalID: acct.ID}).Find(&bindings).Error)
	require.Len(t, bindings, 1)
	require.Equal(t, editor.ID, bindings[0].RoleID)
	require.Equal(t, permissions.KindOrg, bindings[0].ScopeKind)
	require.Equal(t, org.ID, bindings[0].ScopeID)
	require.NoError(t, svc.db.Where(app.AccessAuditEvent{OrgID: org.ID, AccountID: acct.ID, Source: "self_signup"}).Take(&app.AccessAuditEvent{}).Error)

	require.NoError(t, svc.acctClient.RemoveOrgAccess(ctx, org.ID, acct.ID, false))
	again, err := svc.resolveAccount(context.Background(), ip, user)
	require.NoError(t, err)
	require.Equal(t, acct.ID, again.ID)
	require.NoError(t, svc.db.Where(app.RoleBinding{PrincipalID: acct.ID}).Find(&bindings).Error)
	require.Empty(t, bindings)
}

func (s *AccountIdentityTestSuite) TestSelfSignupRespectsScopedInvite() {
	t := s.T()
	ctx, admin := s.service.Seeder.EnsureAccount(context.Background(), t)
	ctx, org := s.service.Seeder.EnsureOrg(ctx, t)
	svc, ip, user := s.signupService(org.ID)
	auth := authz.New(authz.Params{DB: svc.db})
	require.NoError(t, auth.EnsureStandardRoles(ctx, org.ID))
	reader, err := auth.StandardRole(ctx, org.ID, roles.AppReader)
	require.NoError(t, err)
	scope := permissions.BindingScope{Kind: permissions.KindApp, ID: s.service.Seeder.CreateApp(ctx, t).ID}
	invite := &app.OrgInvite{OrgID: org.ID, CreatedByID: admin.ID, Email: user.Email, Status: app.OrgInviteStatusPending,
		Bindings: []app.OrgInviteBinding{{RoleID: reader.ID, Scope: scope}}}
	require.NoError(t, svc.db.Create(invite).Error)
	require.NoError(t, svc.db.Model(invite).UpdateColumn("email", strings.ToUpper(user.Email)).Error)

	acct, err := svc.resolveAccount(context.Background(), ip, user)
	require.NoError(t, err)
	var bindings []app.RoleBinding
	require.NoError(t, svc.db.Where(app.RoleBinding{PrincipalID: acct.ID}).Find(&bindings).Error)
	require.Empty(t, bindings)
	require.NoError(t, svc.acctClient.AcceptInvite(cctx.SetAccountContext(context.Background(), acct), invite, acct))
	require.NoError(t, svc.db.Where(app.RoleBinding{PrincipalID: acct.ID}).Find(&bindings).Error)
	require.Len(t, bindings, 1)
	require.Equal(t, reader.ID, bindings[0].RoleID)
	require.Equal(t, scope.ID, bindings[0].ScopeID)
	require.Equal(t, scope.Kind, bindings[0].ScopeKind)
}

func (s *AccountIdentityTestSuite) TestSelfSignupFailureLeavesNoAccountOrIdentity() {
	t := s.T()
	ctx := context.Background()
	org := s.service.Seeder.CreateOrg(ctx, t)
	svc, ip, user := s.signupService(org.ID)
	svc.cfg.DisableAccountSignup = true
	_, err := svc.resolveAccount(ctx, ip, user)
	require.ErrorIs(t, err, ErrAccountSignupDisabled)

	svc.cfg.DisableAccountSignup = false
	_, err = svc.resolveAccount(ctx, ip, user)
	require.ErrorIs(t, err, gorm.ErrRecordNotFound)
	require.ErrorContains(t, err, "resolve self-signup role")
	require.ErrorIs(t, svc.db.Unscoped().Where(app.Account{Email: user.Email}).Take(&app.Account{}).Error, gorm.ErrRecordNotFound)
	require.ErrorIs(t, svc.db.Unscoped().Where(app.AccountIdentity{Sub: user.Subject}).Take(&app.AccountIdentity{}).Error, gorm.ErrRecordNotFound)
}

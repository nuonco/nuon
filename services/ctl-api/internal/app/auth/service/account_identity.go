package service

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"

	"go.uber.org/zap"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/services/ctl-api/internal"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/account"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/auth/providers"
)

var (
	// ErrAccountNotAuthorized is returned when a user tries to authenticate
	// but has no existing account and no pending org invite.
	ErrAccountNotAuthorized = errors.New("account not authorized: no existing account or pending invitation found")

	// ErrEmailDomainNotAllowed is returned when a user tries to authenticate
	// but their email domain is not in the allowed domains list.
	ErrEmailDomainNotAllowed = errors.New("email domain not allowed")

	// ErrAccountSignupDisabled is returned when disable_account_signup is set and
	// login would otherwise create a new account.
	ErrAccountSignupDisabled = errors.New("account signup is disabled")
)

func (s *service) resolveAccount(
	ctx context.Context,
	identityProvider *app.IdentityProvider,
	userInfo *providers.UserInfo,
) (*app.Account, error) {
	// 1. Look up existing account identity by (identity_provider_id, sub)
	var accountIdentity app.AccountIdentity
	err := s.db.WithContext(ctx).
		Preload("Account").
		Where(&app.AccountIdentity{IdentityProviderID: identityProvider.ID, Sub: userInfo.Subject}).
		First(&accountIdentity).Error

	if err == nil {
		// Found existing identity - check if profile needs update
		needsUpdate := false

		// Update if values have changed (including clearing when provider returns empty)
		if accountIdentity.Name != userInfo.Name {
			accountIdentity.Name = userInfo.Name
			needsUpdate = true
		}
		if accountIdentity.Picture != userInfo.Picture {
			accountIdentity.Picture = userInfo.Picture
			needsUpdate = true
		}

		if needsUpdate {
			if err := s.db.WithContext(ctx).
				Model(&accountIdentity).
				Select("name", "picture").
				Updates(&accountIdentity).Error; err != nil {
				s.l.Warn("failed to update identity profile",
					zap.String("identity_id", accountIdentity.ID),
					zap.Error(err))
				// Don't fail the login - just log the warning
			} else {
				s.l.Debug("updated identity profile",
					zap.String("identity_id", accountIdentity.ID),
					zap.String("name", accountIdentity.Name),
					zap.String("picture", accountIdentity.Picture))
			}
		}

		s.l.Debug("found existing account identity",
			zap.String("account_id", accountIdentity.AccountID),
			zap.String("provider_id", identityProvider.ID),
			zap.String("sub", userInfo.Subject))
		return accountIdentity.Account, nil
	}

	if err != gorm.ErrRecordNotFound {
		return nil, fmt.Errorf("failed to lookup account identity: %w", err)
	}

	// 2. No existing identity - check if there's an existing account with this email
	var existingAccount app.Account
	err = s.db.WithContext(ctx).
		Where("email = ?", strings.ToLower(userInfo.Email)).
		First(&existingAccount).Error

	if err == nil {
		// Found existing account by email - link the new identity to it
		s.l.Info("linking new identity to existing account",
			zap.String("account_id", existingAccount.ID),
			zap.String("provider_id", identityProvider.ID),
			zap.String("sub", userInfo.Subject),
			zap.String("email", userInfo.Email))

		return s.linkIdentityToAccount(ctx, &existingAccount, identityProvider, userInfo)
	}

	if err != gorm.ErrRecordNotFound {
		return nil, fmt.Errorf("failed to lookup account by email: %w", err)
	}

	if !s.isEmailDomainAllowed(userInfo.Email) {
		return nil, ErrEmailDomainNotAllowed
	}
	var signupOrgID string
	userJourneys := account.NoUserJourneys()
	if s.isSelfSignupEligible(identityProvider, userInfo) {
		signupOrgID = s.selfSignup.OrgID
	} else if !s.allowAllUsers(identityProvider) {
		var invite app.OrgInvite
		err := s.db.WithContext(ctx).Scopes(app.InviteEmail(userInfo.Email)).
			Where(app.OrgInvite{Status: app.OrgInviteStatusPending}).Take(&invite).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrAccountNotAuthorized
		}
		if err != nil {
			return nil, fmt.Errorf("failed to lookup org invite: %w", err)
		}
	} else if s.cfg.EvaluationJourneyEnabled {
		userJourneys = account.DefaultEvaluationJourney("dashboard")
	}

	if s.cfg.DisableAccountSignup && !internal.IsNuonEmail(userInfo.Email) {
		s.l.Warn("account signup disabled",
			zap.String("provider_id", identityProvider.ID),
			zap.String("sub", userInfo.Subject),
			zap.String("email", userInfo.Email),
			zap.Bool("disable_account_signup", s.cfg.DisableAccountSignup))
		return nil, ErrAccountSignupDisabled
	}

	acct, createdIdentity, err := s.acctClient.CreateAuthAccountWithIdentity(
		ctx,
		userInfo.Email,
		userJourneys,
		app.AccountIdentity{
			IdentityProviderID: identityProvider.ID,
			ProviderType:       identityProvider.ProviderType,
			Sub:                userInfo.Subject,
			Name:               userInfo.Name,
			Picture:            userInfo.Picture,
		},
		signupOrgID,
	)
	if err != nil {
		return nil, err
	}

	s.l.Info("created new account with identity",
		zap.String("account_id", acct.ID),
		zap.String("identity_id", createdIdentity.ID),
		zap.String("provider_id", identityProvider.ID),
		zap.String("email", userInfo.Email))

	return acct, nil
}

// linkIdentityToAccount creates an account_identity record linking an existing account
// to a new identity provider. This is used when a user with an existing account
// authenticates via a new provider.
func (s *service) linkIdentityToAccount(
	ctx context.Context,
	account *app.Account,
	identityProvider *app.IdentityProvider,
	userInfo *providers.UserInfo,
) (*app.Account, error) {
	accountIdentity := &app.AccountIdentity{
		AccountID:          account.ID,
		IdentityProviderID: identityProvider.ID,
		ProviderType:       identityProvider.ProviderType,
		Sub:                userInfo.Subject,
		Name:               userInfo.Name,
		Picture:            userInfo.Picture,
	}

	if err := s.db.WithContext(ctx).Create(accountIdentity).Error; err != nil {
		return nil, fmt.Errorf("failed to create account identity: %w", err)
	}

	s.l.Info("linked identity to existing account",
		zap.String("account_id", account.ID),
		zap.String("identity_id", accountIdentity.ID),
		zap.String("provider_id", identityProvider.ID),
		zap.String("email", userInfo.Email))

	return account, nil
}

func (s *service) isSelfSignupEligible(identityProvider *app.IdentityProvider, userInfo *providers.UserInfo) bool {
	if !s.selfSignup.Enabled() || !userInfo.EmailVerified || !app.IsEnvIdentityProviderID(identityProvider.ID) {
		return false
	}
	if !s.selfSignup.AllowsEmail(userInfo.Email) {
		return false
	}
	switch identityProvider.ProviderType {
	case app.ProviderTypeGoogle:
		hd, _ := userInfo.RawClaims["hd"].(string)
		return slices.Contains(s.selfSignup.Domains, strings.ToLower(strings.TrimSpace(hd)))
	case app.ProviderTypeOIDC:
		return true
	default:
		return false
	}
}

func (s *service) signupJoinURL(ctx context.Context, acct *app.Account, requestedURL string) (string, error) {
	if !s.selfSignup.Enabled() || s.cfg.AppURL == "" {
		return "", nil
	}
	offers, err := s.acctClient.ListSignupOffers(ctx, acct)
	if err != nil || len(offers) == 0 {
		return "", err
	}
	member := *acct
	if err := s.acctClient.LoadMemberships(ctx, &member); err != nil {
		return "", err
	}
	if len(member.OrgIDs) > 0 {
		return "", nil
	}
	var invites int64
	if err := s.db.WithContext(ctx).Model(&app.OrgInvite{}).Scopes(app.InviteEmail(acct.Email)).
		Where(app.OrgInvite{Status: app.OrgInviteStatusPending}).Count(&invites).Error; err != nil {
		return "", err
	}
	if invites > 0 {
		return "", nil
	}
	joinURL := strings.TrimRight(s.cfg.AppURL, "/") + "/join"
	if requestedURL != "" {
		joinURL += "?" + url.Values{"url": {requestedURL}}.Encode()
	}
	return joinURL, nil
}

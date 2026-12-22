package account

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/nuonco/nuon/services/ctl-api/internal"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/roles"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
)

type SignupOffer struct {
	ID         string            `json:"id"`
	OrgID      string            `json:"org_id"`
	OrgName    string            `json:"org_name"`
	OrgLogoURL string            `json:"org_logo_url"`
	Roles      []SignupOfferRole `json:"roles"`
}

type SignupOfferRole struct {
	Key         roles.Key `json:"key"`
	Title       string    `json:"title"`
	Description string    `json:"description"`
}

func (c *Client) createSignupOffer(orgID string, acct *app.Account, identityProviderID string) error {
	var invite app.OrgInvite
	err := c.db.Scopes(app.InviteEmail(acct.Email)).Where(app.OrgInvite{OrgID: orgID, Status: app.OrgInviteStatusPending}).Take(&invite).Error
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	return c.db.Create(&app.OrgSignupOffer{
		AccountID: acct.ID, OrgID: orgID, IdentityProviderID: identityProviderID, Status: app.OrgSignupOfferStatusPending,
	}).Error
}

func (c *Client) ListSignupOffers(ctx context.Context, acct *app.Account) ([]SignupOffer, error) {
	result := []SignupOffer{}
	policy, err := c.cfg.SelfSignupConfig()
	if err != nil {
		return nil, err
	}
	if !policy.Enabled() {
		return result, nil
	}
	var offers []app.OrgSignupOffer
	if err := c.db.WithContext(ctx).InnerJoins("Org").
		Where(app.OrgSignupOffer{AccountID: acct.ID, OrgID: policy.OrgID, Status: app.OrgSignupOfferStatusPending}).
		Find(&offers).Error; err != nil {
		return nil, err
	}
	for _, offer := range offers {
		if !c.signupOfferValid(policy, &offer, acct.Email) {
			continue
		}
		role, err := c.authzClient.StandardRole(ctx, offer.OrgID, policy.Role)
		if err != nil {
			return nil, fmt.Errorf("resolve self-signup role: %w", err)
		}
		result = append(result, SignupOffer{
			ID: offer.ID, OrgID: offer.OrgID, OrgName: offer.Org.Name, OrgLogoURL: offer.Org.LogoURL,
			Roles: []SignupOfferRole{{Key: policy.Role, Title: role.Title, Description: role.Description}},
		})
	}
	return result, nil
}

func (c *Client) AcceptSignupOffer(ctx context.Context, offerID string, acct *app.Account) (*app.OrgSignupOffer, error) {
	ctx = cctx.Snapshot(ctx)
	policy, err := c.cfg.SelfSignupConfig()
	if err != nil {
		return nil, err
	}
	var offer app.OrgSignupOffer
	if err := c.db.WithContext(ctx).Where(app.OrgSignupOffer{ID: offerID, AccountID: acct.ID}, "id", "account_id").Take(&offer).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, stderr.ErrNotFound{Err: err, Description: "signup offer not found"}
		}
		return nil, err
	}
	err = c.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockOrgMembership(tx, offer.OrgID); err != nil {
			return err
		}
		member, err := lockCustomerAccount(tx, offer.OrgID, acct.ID)
		if err != nil {
			return err
		}
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Take(&offer).Error; err != nil {
			return err
		}
		if offer.Status == app.OrgSignupOfferStatusAccepted {
			return nil
		}
		if offer.Status != app.OrgSignupOfferStatusPending || !c.signupOfferValid(policy, &offer, member.Email) {
			return accessFailure(http.StatusConflict, "signup_offer_unavailable", "This offer is no longer available. Ask an org admin for an invite.")
		}
		return c.withDB(tx).auditAccess(ctx, offer.OrgID, member.ID, "self_signup", func(ctx context.Context, client *Client) error {
			role, err := client.authzClient.StandardRole(ctx, offer.OrgID, policy.Role)
			if err != nil {
				return fmt.Errorf("resolve self-signup role: %w", err)
			}
			if err := client.applyInviteBindings(ctx, offer.OrgID, member.ID, []app.OrgInviteBinding{{
				RoleID: role.ID, Scope: permissions.BindingScope{Kind: permissions.KindOrg, ID: offer.OrgID},
			}}); err != nil {
				return err
			}
			return client.db.Model(&offer).Updates(app.OrgSignupOffer{Status: app.OrgSignupOfferStatusAccepted}).Error
		})
	})
	if err != nil {
		return nil, err
	}
	return &offer, nil
}

func (c *Client) signupOfferValid(policy internal.SelfSignupConfig, offer *app.OrgSignupOffer, email string) bool {
	return policy.Enabled() && policy.OrgID == offer.OrgID && policy.AllowsEmail(email) &&
		offer.IdentityProviderID == app.EnvIdentityProviderID(app.ProviderType(c.cfg.NuonAuthProviderType))
}

func supersedeSignupOffers(tx *gorm.DB, orgID, accountID string) error {
	return tx.Model(&app.OrgSignupOffer{}).
		Where(app.OrgSignupOffer{OrgID: orgID, AccountID: accountID, Status: app.OrgSignupOfferStatusPending}, "org_id", "account_id", "status").
		Updates(app.OrgSignupOffer{Status: app.OrgSignupOfferStatusSuperseded}).Error
}

func supersedeSignupOffersByEmail(tx *gorm.DB, orgID, email string) error {
	var accountIDs []string
	if err := tx.Model(&app.Account{}).Where("LOWER(email) = ?", strings.ToLower(email)).Pluck("id", &accountIDs).Error; err != nil {
		return err
	}
	for _, accountID := range accountIDs {
		if err := supersedeSignupOffers(tx, orgID, accountID); err != nil {
			return err
		}
	}
	return nil
}

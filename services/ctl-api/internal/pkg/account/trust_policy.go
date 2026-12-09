package account

import (
	"context"
	"fmt"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/nuonco/nuon/pkg/shortid/domains"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
)

func (c *Client) CreateTrustPolicy(ctx context.Context, policy *app.OIDCTrustPolicy) error {
	return c.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		client := c.withDB(tx)
		if err := client.lockManagementCaller(ctx, policy.OrgID, ""); err != nil {
			return err
		}
		authority, err := client.authzClient.LoadManagementAuthority(ctx, policy.OrgID)
		if err != nil {
			return err
		}
		if err := authority.RequireAnyOrgOperation(policy.OrgID, permissions.TrustPolicyCreate); err != nil {
			return err
		}
		if err := client.requirePresetGrant(ctx, policy.OrgID, app.RoleType(policy.Role), authority); err != nil {
			return err
		}
		acct, err := client.CreateOrgServiceAccount(ctx, policy.OrgID, policy.OrgID+"-oidc-"+domains.NewAccountID(), "", app.RoleType(policy.Role))
		if err != nil {
			return err
		}
		policy.ServiceAccountID = acct.ID
		return tx.Create(policy).Error
	})
}

func (c *Client) UpdateTrustPolicy(ctx context.Context, policy *app.OIDCTrustPolicy) error {
	if policy == nil || policy.ID == "" {
		return fmt.Errorf("trust policy is required")
	}
	return c.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		client := c.withDB(tx)
		current, authority, err := client.manageTrustPolicy(ctx, policy.OrgID, policy.ID, permissions.TrustPolicyUpdate)
		if err != nil {
			return err
		}
		if current.ServiceAccountID != policy.ServiceAccountID || !current.UpdatedAt.Equal(policy.UpdatedAt) {
			return fmt.Errorf("trust policy changed during update; retry the request")
		}
		if err := client.requirePresetGrant(ctx, policy.OrgID, app.RoleType(policy.Role), authority); err != nil {
			return err
		}
		if current.Role != policy.Role {
			if err := c.withDB(tx).SetOrgRole(ctx, current.OrgID, current.ServiceAccountID, app.RoleType(policy.Role)); err != nil {
				return err
			}
		}
		if !policy.Enabled {
			if err := RevokeDerivedCredentials(tx, app.TokenSourceTypeOIDCTrustPolicy, []string{policy.ID}); err != nil {
				return err
			}
		}
		return tx.Model(policy).Select("name", "enabled", "issuer_url", "audience", "claim_conditions", "role", "token_duration_seconds", "updated_at").Updates(policy).Error
	})
}

func (c *Client) DeleteTrustPolicy(ctx context.Context, orgID, policyID string) error {
	return c.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		policy, _, err := c.withDB(tx).manageTrustPolicy(ctx, orgID, policyID, permissions.TrustPolicyDelete)
		if err != nil {
			return err
		}
		if err := RevokeDerivedCredentials(tx, app.TokenSourceTypeOIDCTrustPolicy, []string{policy.ID}); err != nil {
			return err
		}
		if err := tx.Delete(policy).Error; err != nil {
			return err
		}
		return deleteServiceAccount(tx, policy.ServiceAccountID)
	})
}

func (c *Client) manageTrustPolicy(ctx context.Context, orgID, policyID string, operation permissions.OperationID) (*app.OIDCTrustPolicy, *authz.Authority, error) {
	if err := lockOrgMembership(c.db, orgID); err != nil {
		return nil, nil, err
	}
	var policy app.OIDCTrustPolicy
	if err := c.db.Where(app.OIDCTrustPolicy{ID: policyID, OrgID: orgID}).Take(&policy).Error; err != nil {
		return nil, nil, err
	}
	if err := c.lockManagementCaller(ctx, orgID, policy.ServiceAccountID); err != nil {
		return nil, nil, err
	}
	authority, err := c.authzClient.LoadManagementAuthority(ctx, orgID)
	if err != nil {
		return nil, nil, err
	}
	if err := authority.RequireAnyOrgOperation(orgID, operation); err != nil {
		return nil, nil, err
	}
	locked, err := lockTrustPolicy(c.db, orgID, policyID)
	return locked, authority, err
}

func lockTrustPolicy(tx *gorm.DB, orgID, policyID string) (*app.OIDCTrustPolicy, error) {
	if policyID == "" {
		return nil, fmt.Errorf("trust policy ID is required")
	}
	if err := lockOrgMembership(tx, orgID); err != nil {
		return nil, err
	}
	var policy app.OIDCTrustPolicy
	if err := tx.Where(app.OIDCTrustPolicy{ID: policyID, OrgID: orgID}).Take(&policy).Error; err != nil {
		return nil, err
	}
	// Updates and deletes go on to change the account's roles or delete it under
	// FOR UPDATE; taking that strength now avoids upgrading a weaker lock.
	if err := tx.Select("id").Clauses(clause.Locking{Strength: "UPDATE"}).
		Where(app.Account{ID: policy.ServiceAccountID}).Take(&app.Account{}).Error; err != nil {
		return nil, err
	}
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where(app.OIDCTrustPolicy{ID: policyID, OrgID: orgID, ServiceAccountID: policy.ServiceAccountID}).Take(&policy).Error; err != nil {
		return nil, err
	}
	return &policy, nil
}

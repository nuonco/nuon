package account

import (
	"context"
	"fmt"

	"gorm.io/gorm"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
)

// TODO(jm): this entire file should probably live in `pkg/account`
func (m *Client) FetchAccount(ctx context.Context, acctID string) (*app.Account, error) {
	return m.loadAccount(ctx, m.db.Where(&app.Account{ID: acctID}, "ID"), fmt.Sprintf("unable to fetch account %s", acctID), true)
}

func (m *Client) FetchAccountIdentity(ctx context.Context, acctID string) (*app.Account, error) {
	return m.loadAccount(ctx, m.db.Where(&app.Account{ID: acctID}, "ID"), fmt.Sprintf("unable to fetch account %s", acctID), false)
}

// FetchNativeAccount loads identity and memberships backed by live native grants.
// Accounts with no grants still authenticate, but have no organization access.
func (c *Client) FetchNativeAccount(ctx context.Context, accountID string) (*app.Account, error) {
	return c.FetchAccount(ctx, accountID)
}

// LoadMemberships replaces derived membership with live native grants, preserving
// identity and other preloaded account data.
func (c *Client) LoadMemberships(ctx context.Context, acct *app.Account) error {
	acct.OrgIDs = []string{}
	acct.Orgs = nil
	var orgs []*app.Org
	bindings := c.db.Model(&app.RoleBinding{}).Select("org_id").Where(app.RoleBinding{
		PrincipalType: app.BindingPrincipalAccount, PrincipalID: acct.ID,
	})
	if err := c.db.WithContext(ctx).Where("id IN (?)", bindings).Order("id").Find(&orgs).Error; err != nil {
		return err
	}
	for _, org := range orgs {
		grants, err := c.authzClient.LoadBindingGrants(ctx, org.ID, acct.ID)
		if err != nil {
			return err
		}
		if len(grants) != 0 {
			acct.OrgIDs = append(acct.OrgIDs, org.ID)
			acct.Orgs = append(acct.Orgs, org)
		}
	}
	return nil
}

func (m *Client) loadAccount(ctx context.Context, query *gorm.DB, lookupDescription string, withMemberships bool) (*app.Account, error) {
	acct := app.Account{}
	res := query.WithContext(ctx).
		First(&acct)
	if res.Error != nil {
		return nil, fmt.Errorf("%s: %w", lookupDescription, res.Error)
	}

	if withMemberships {
		if err := m.LoadMemberships(ctx, &acct); err != nil {
			return nil, fmt.Errorf("unable to load account memberships: %w", err)
		}
	}

	return &acct, nil
}

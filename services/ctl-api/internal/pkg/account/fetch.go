package account

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"gorm.io/gorm"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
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

// FetchAccountWithSoleOrgAuthority loads effective memberships and returns authority
// only for a sole org. Multi-org accounts must select an org explicitly.
func (c *Client) FetchAccountWithSoleOrgAuthority(ctx context.Context, accountID, credentialID string) (*app.Account, *authz.Authority, error) {
	acct, err := c.FetchAccountIdentity(ctx, accountID)
	if err != nil {
		return nil, nil, err
	}
	var soleOrgAuthority *authz.Authority
	err = c.loadMemberships(ctx, acct, func(orgID string) (bool, error) {
		authority, err := c.authzClient.LoadAuthority(ctx, authz.Identity{
			AccountID: accountID, CredentialID: credentialID, OrgID: orgID,
		})
		if err != nil {
			return false, err
		}
		if !authority.HasGrants() {
			return false, nil
		}
		soleOrgAuthority = authority
		return true, nil
	})
	if err != nil {
		return nil, nil, err
	}
	if len(acct.OrgIDs) != 1 {
		soleOrgAuthority = nil
	}
	return acct, soleOrgAuthority, nil
}

// LoadMemberships replaces derived membership with live native grants, preserving
// identity and other preloaded account data.
func (c *Client) LoadMemberships(ctx context.Context, acct *app.Account) error {
	return c.loadMemberships(ctx, acct, func(orgID string) (bool, error) {
		grants, err := c.authzClient.LoadBindingGrants(ctx, orgID, acct.ID)
		return len(grants) != 0, err
	})
}

func (c *Client) HasOrgMembership(ctx context.Context, accountID, orgID string) (bool, error) {
	scope := permissions.Scope{Kind: permissions.KindOrg, OrgID: orgID, ID: orgID}
	if scope.ValidateShape() != nil || !utf8.ValidString(orgID) || strings.ContainsRune(orgID, 0) {
		return false, nil
	}
	grants, err := c.authzClient.LoadBindingGrants(ctx, orgID, accountID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, nil
	}
	return len(grants) != 0, err
}

func (c *Client) loadMemberships(ctx context.Context, acct *app.Account, hasGrants func(string) (bool, error)) error {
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
		member, err := hasGrants(org.ID)
		if err != nil {
			return err
		}
		if member {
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

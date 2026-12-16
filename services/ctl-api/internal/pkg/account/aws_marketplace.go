package account

import (
	"context"
	"errors"
	"fmt"

	"gorm.io/gorm"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/plugins"
)

// EnsureAWSMarketplace returns the org's AWS Marketplace service account,
// which acts for buyers on the fulfillment and launch pages and for agreement
// events. It holds no roles or credentials, so it only attributes the
// installs and workflows those flows create.
func (c *Client) EnsureAWSMarketplace(ctx context.Context, orgID string) (*app.Account, error) {
	if orgID == "" {
		return nil, fmt.Errorf("org ID is required")
	}
	req := ManagedServiceAccountRequest{
		OrgID: orgID, OwnerType: plugins.TableName(c.db, app.Org{}), OwnerID: orgID,
		Purpose: app.ManagedServiceAccountPurposeAWSMarketplace, InstanceKey: "default", Name: "AWS Marketplace",
	}

	var existing app.ManagedServiceAccount
	err := c.db.WithContext(ctx).Where(app.ManagedServiceAccount{
		OrgID: req.OrgID, OwnerType: req.OwnerType, OwnerID: req.OwnerID,
		Purpose: req.Purpose, InstanceKey: req.InstanceKey,
	}).Take(&existing).Error
	if err == nil {
		return c.findAccountIdentity(ctx, existing.AccountID)
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, fmt.Errorf("load aws marketplace service account: %w", err)
	}

	var acct *app.Account
	err = c.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		client := c.withDB(tx)
		binding, err := client.EnsureManagedServiceAccount(ctx, req)
		if err != nil {
			return err
		}
		acct, err = client.findAccountIdentity(ctx, binding.AccountID)
		return err
	})
	return acct, err
}

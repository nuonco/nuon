package account

import (
	"context"
	"fmt"
	"strings"

	"gorm.io/gorm"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
)

func ServiceAccountEmail(id string) string {
	return fmt.Sprintf("%s@serviceaccount.nuon.co", id)
}

func (c *Client) FindAccount(ctx context.Context, emailOrSubjectOrID string) (*app.Account, error) {
	return c.loadAccount(ctx, c.accountQuery(emailOrSubjectOrID), fmt.Sprintf("unable to find account %s", emailOrSubjectOrID), true)
}

func (c *Client) findAccountIdentity(ctx context.Context, emailOrSubjectOrID string) (*app.Account, error) {
	var acct app.Account
	err := c.accountQuery(emailOrSubjectOrID).WithContext(ctx).First(&acct).Error
	return &acct, err
}

func (c *Client) accountQuery(emailOrSubjectOrID string) *gorm.DB {
	return c.db.
		Distinct().
		Where("email = ?", strings.ToLower(emailOrSubjectOrID)).
		Or(app.Account{
			Subject: emailOrSubjectOrID,
		}).
		Or(app.Account{
			ID: emailOrSubjectOrID,
		})
}

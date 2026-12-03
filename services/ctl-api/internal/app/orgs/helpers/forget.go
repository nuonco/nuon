package helpers

import (
	"context"
	"fmt"

	"gorm.io/gorm"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/account"
)

func (h *Helpers) Forget(ctx context.Context, orgID string) error {
	return h.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := account.New(account.Params{DB: tx}).DeleteOrgServiceAccounts(ctx, orgID); err != nil {
			return err
		}
		if err := tx.Where(app.RoleBinding{OrgID: orgID}).Delete(&app.RoleBinding{}).Error; err != nil {
			return fmt.Errorf("unable to forget org bindings: %w", err)
		}
		// Soft delete roles (and their join-table entries) so the Account AfterQuery
		// hook no longer tries to dereference the now-deleted org.
		if err := tx.Where("org_id = ?", orgID).Delete(&app.Role{}).Error; err != nil {
			return fmt.Errorf("unable to forget org roles: %w", err)
		}
		res := tx.Delete(&app.Org{ID: orgID})
		if res.Error != nil {
			return fmt.Errorf("unable to forget org: %w", res.Error)
		}
		if res.RowsAffected < 1 {
			return fmt.Errorf("org not found %w", gorm.ErrRecordNotFound)
		}
		return nil
	})
}

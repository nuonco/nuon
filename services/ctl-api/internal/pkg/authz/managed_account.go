package authz

import (
	"fmt"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
)

func RequireUserManaged(tx *gorm.DB, accountID string) error {
	// Struct filters drop zero values, so an empty id would lock an arbitrary
	// account and count every managed service account.
	if accountID == "" {
		return gorm.ErrRecordNotFound
	}
	var acct struct{ ID string }
	if err := tx.Model(&app.Account{}).Select("id").
		Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("id = ?", accountID).Take(&acct).Error; err != nil {
		return fmt.Errorf("lock account for management: %w", err)
	}
	var count int64
	if err := tx.Model(&app.ManagedServiceAccount{}).
		Where("account_id = ?", accountID).Count(&count).Error; err != nil {
		return fmt.Errorf("load managed service account ownership: %w", err)
	}
	if count == 0 {
		if err := tx.Model(&app.RoleBinding{}).
			Joins("LEFT JOIN role_definitions ON role_definitions.id = role_bindings.role_id AND role_definitions.org_id = role_bindings.org_id").
			Where(app.RoleBinding{PrincipalType: app.BindingPrincipalAccount, PrincipalID: accountID}).
			Where("role_bindings.source = ? OR role_definitions.workload_only", app.BindingSourceSystem).
			Count(&count).Error; err != nil {
			return fmt.Errorf("load system role bindings: %w", err)
		}
	}
	if count != 0 {
		return stderr.ErrAuthorization{
			Err:         fmt.Errorf("service account is managed by its owning resource"),
			Description: "manage this service account through its owning resource",
			Code:        "resource_managed_account",
		}
	}
	return nil
}

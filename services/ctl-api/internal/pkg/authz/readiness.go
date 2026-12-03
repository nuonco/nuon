package authz

import (
	"context"
	"fmt"

	"gorm.io/gorm"

	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/plugins/migrations"
)

// NativeCutoverMigration is the completion record written by the offline data
// conversion after validating all cohorts, including an initially empty database.
const NativeCutoverMigration = "native_rbac_cutover"

func RequireNativeCutover(ctx context.Context, db *gorm.DB) error {
	var migration migrations.MigrationModel
	if err := db.WithContext(ctx).Where(migrations.MigrationModel{Name: NativeCutoverMigration}).Take(&migration).Error; err != nil {
		return fmt.Errorf("native RBAC cutover is not complete: %w", err)
	}
	if migration.Status != migrations.MigrationStatusApplied {
		return fmt.Errorf("native RBAC cutover is not complete: %s", migration.Status)
	}
	return nil
}

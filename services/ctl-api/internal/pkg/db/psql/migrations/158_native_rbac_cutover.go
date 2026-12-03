package migrations

import (
	"context"
	"fmt"

	"gorm.io/gorm"

	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/migration"
	dbmigrations "github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/plugins/migrations"
)

func (m *Migrations) Migration158NativeRBACCutover(ctx context.Context, db *gorm.DB) error {
	// The runner can skip an in-progress claim. Conversion requires completed
	// predecessors, especially the historical policy and ownership backfills.
	for _, previous := range m.All() {
		if previous.Name == authz.NativeCutoverMigration {
			break
		}
		if previous.Disabled || previous.AlwaysRun {
			continue
		}
		var record dbmigrations.MigrationModel
		if err := db.WithContext(ctx).Where(dbmigrations.MigrationModel{Name: previous.Name}).Take(&record).Error; err != nil {
			return fmt.Errorf("native RBAC prerequisite %s: %w", previous.Name, err)
		}
		if record.Status != dbmigrations.MigrationStatusApplied {
			return fmt.Errorf("native RBAC prerequisite %s is %s", previous.Name, record.Status)
		}
	}
	return migration.Convert(ctx, db, m.l)
}

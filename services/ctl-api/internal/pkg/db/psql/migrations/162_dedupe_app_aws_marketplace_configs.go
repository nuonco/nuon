package migrations

import (
	"context"

	"gorm.io/gorm"
)

// Migration162DedupeAppAWSMarketplaceConfigs keeps the newest live marketplace
// config per app config before enforcing uniqueness. The unique index cannot live
// in the model's Indexes because those are created before global migrations run,
// so an existing duplicate would fail the index and block every later migration.
func (m *Migrations) Migration162DedupeAppAWSMarketplaceConfigs(ctx context.Context, db *gorm.DB) error {
	const name = "idx_app_aws_marketplace_configs_app_config_id_live_uq"

	var invalid bool
	if err := db.WithContext(ctx).Raw(`
		SELECT EXISTS (
			SELECT 1 FROM pg_index i JOIN pg_class c ON c.oid = i.indexrelid
			WHERE c.relname = ? AND NOT i.indisvalid
		)`, name).Scan(&invalid).Error; err != nil {
		return err
	}
	if invalid {
		if err := db.WithContext(ctx).Exec(`DROP INDEX CONCURRENTLY IF EXISTS ` + name).Error; err != nil {
			return err
		}
	}

	if err := db.WithContext(ctx).Exec(`
		UPDATE app_aws_marketplace_configs c
		SET deleted_at = EXTRACT(EPOCH FROM now())::bigint + d.rn, updated_at = now()
		FROM (
			SELECT id, ROW_NUMBER() OVER (
				PARTITION BY app_config_id
				ORDER BY created_at DESC, id DESC
			) AS rn
			FROM app_aws_marketplace_configs
			WHERE deleted_at = 0
		) d
		WHERE c.id = d.id AND d.rn > 1
	`).Error; err != nil {
		return err
	}

	if err := db.WithContext(ctx).Exec(`DROP INDEX CONCURRENTLY IF EXISTS idx_app_aws_marketplace_configs_app_config_id_deleted_at`).Error; err != nil {
		return err
	}

	return db.WithContext(ctx).Exec(`CREATE UNIQUE INDEX CONCURRENTLY IF NOT EXISTS ` + name + `
ON app_aws_marketplace_configs (app_config_id) WHERE deleted_at = 0`).Error
}

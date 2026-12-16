package migrations

import (
	"context"

	"gorm.io/gorm"
)

// Migration164AppAWSMarketplaceTemplateRevisionTitleUnique keeps one live
// revision per app and Quick Launch template title, preferring the one Nuon
// submitted, then the newest, before enforcing uniqueness. Like migration 162,
// the index is not in the model's Indexes because an existing duplicate would
// fail it before this migration could remove the duplicate.
func (m *Migrations) Migration164AppAWSMarketplaceTemplateRevisionTitleUnique(ctx context.Context, db *gorm.DB) error {
	const name = "idx_app_aws_mp_template_revisions_app_title_uq"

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
		UPDATE app_aws_marketplace_template_revisions r
		SET deleted_at = EXTRACT(EPOCH FROM now())::bigint + d.rn, updated_at = now()
		FROM (
			SELECT id, ROW_NUMBER() OVER (
				PARTITION BY app_id, title
				ORDER BY (package_hash IS NULL), created_at DESC, id DESC
			) AS rn
			FROM app_aws_marketplace_template_revisions
			WHERE deleted_at = 0
		) d
		WHERE r.id = d.id AND d.rn > 1
	`).Error; err != nil {
		return err
	}

	return db.WithContext(ctx).Exec(`CREATE UNIQUE INDEX CONCURRENTLY IF NOT EXISTS ` + name + `
ON app_aws_marketplace_template_revisions (app_id, title) WHERE deleted_at = 0`).Error
}

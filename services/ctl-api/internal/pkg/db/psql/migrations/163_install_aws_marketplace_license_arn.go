package migrations

import (
	"context"

	"gorm.io/gorm"
)

func (m *Migrations) Migration163InstallAWSMarketplaceLicenseARN(ctx context.Context, db *gorm.DB) error {
	return db.WithContext(ctx).Exec(`ALTER TABLE installs ADD COLUMN IF NOT EXISTS aws_marketplace_license_arn TEXT`).Error
}

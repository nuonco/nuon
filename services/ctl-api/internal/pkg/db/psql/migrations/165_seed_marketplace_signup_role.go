package migrations

import (
	"context"

	"gorm.io/gorm"
)

func (m *Migrations) Migration165SeedMarketplaceSignupRole(ctx context.Context, db *gorm.DB) error {
	return m.seedStandardRoles(ctx, db)
}

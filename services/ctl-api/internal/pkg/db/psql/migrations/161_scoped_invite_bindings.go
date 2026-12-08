package migrations

import (
	"context"
	"fmt"

	"gorm.io/gorm"

	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz"
)

func (m *Migrations) Migration161ScopedInviteBindings(ctx context.Context, db *gorm.DB) error {
	if err := authz.RequireNativeCutover(ctx, db); err != nil {
		return err
	}
	if err := db.WithContext(ctx).Exec(`
		UPDATE org_invites
		SET bindings = jsonb_build_array(jsonb_build_object(
			'role_id', role_definitions.id,
			'scope', jsonb_build_object('kind', 'org', 'id', org_invites.org_id)))
		FROM role_definitions
		WHERE org_invites.bindings IS NULL
			AND org_invites.status = 'pending'
			AND org_invites.deleted_at = 0
			AND role_definitions.org_id = org_invites.org_id
			AND role_definitions.managed
			AND role_definitions.deleted_at = 0
			AND role_definitions.system_key = CASE COALESCE(org_invites.role_type, '')
				WHEN '' THEN 'org_admin'
				WHEN 'org_admin' THEN 'org_admin'
				WHEN 'org_read_only' THEN 'org_reader'
			END`).Error; err != nil {
		return fmt.Errorf("convert pending invite roles: %w", err)
	}
	return nil
}

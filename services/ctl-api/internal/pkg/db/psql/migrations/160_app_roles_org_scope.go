package migrations

import (
	"context"
	"fmt"

	"go.uber.org/zap"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/roles"
)

func (m *Migrations) Migration160AppRolesOrgScope(ctx context.Context, db *gorm.DB) error {
	for _, role := range []struct {
		key         roles.Key
		description string
	}{
		{roles.AppEditor, "Manage the scoped apps' configuration, branches, builds and automation, and create and operate their installs, including future apps and installs within the scope. Cannot create or delete apps, delete or forget installs, or manage access."},
		{roles.AppAdmin, "Manage the scoped apps and their installs, including deleting or forgetting installs. Cannot create or delete apps or manage access."},
	} {
		res := db.WithContext(ctx).Model(&app.RoleDefinition{}).
			Where(app.RoleDefinition{SystemKey: &role.key, Managed: true}).
			UpdateColumns(map[string]any{"description": role.description, "scopes": gorm.Expr("?::jsonb", `["org","app"]`)})
		if res.Error != nil {
			return fmt.Errorf("update %s: %w", role.key, res.Error)
		}
		m.l.Info("widened standard app role to org scope", zap.String("role", string(role.key)), zap.Int64("rows", res.RowsAffected))
	}
	return nil
}

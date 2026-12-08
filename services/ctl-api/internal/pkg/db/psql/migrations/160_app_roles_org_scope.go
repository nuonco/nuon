package migrations

import (
	"context"
	"encoding/json"
	"fmt"

	"go.uber.org/zap"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/roles"
)

var appRoleDescriptionsV1 = map[roles.Key]string{
	roles.AppEditor: "Manage this app's configuration, branches, builds and automation, and create and operate its installs, including future installs. Cannot delete or forget installs, delete the app or manage access.",
	roles.AppAdmin:  "Manage this app and its installs, including deleting or forgetting installs. Cannot delete the app or manage access.",
}

func (m *Migrations) Migration160AppRolesOrgScope(ctx context.Context, db *gorm.DB) error {
	for key, previous := range appRoleDescriptionsV1 {
		template, err := roles.Lookup(key)
		if err != nil {
			return err
		}
		scopes, err := json.Marshal(template.Scopes)
		if err != nil {
			return err
		}
		res := db.WithContext(ctx).Model(&app.RoleDefinition{}).
			Where(app.RoleDefinition{SystemKey: &key, Description: previous, Managed: true}).
			Where("scopes = ?::jsonb", `["app"]`).
			UpdateColumns(map[string]any{"description": template.Description, "scopes": gorm.Expr("?::jsonb", string(scopes))})
		if res.Error != nil {
			return fmt.Errorf("update %s: %w", key, res.Error)
		}
		m.l.Info("widened standard app role to org scope", zap.String("role", string(key)), zap.Int64("rows", res.RowsAffected))
	}
	return nil
}

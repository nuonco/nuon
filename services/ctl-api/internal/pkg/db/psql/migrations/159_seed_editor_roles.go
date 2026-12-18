package migrations

import (
	"context"
	"errors"
	"fmt"

	"go.uber.org/zap"

	"gorm.io/gorm"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/roles"
)

const installEditorDescriptionV1 = "Configure installs, execute configured operations and control workflows, including operational teardown."

func (m *Migrations) Migration159SeedEditorRoles(ctx context.Context, db *gorm.DB) error {
	installEditor, err := roles.Lookup(roles.InstallEditor)
	if err != nil {
		return err
	}
	key := roles.InstallEditor
	if err := db.WithContext(ctx).Model(&app.RoleDefinition{}).
		Where(app.RoleDefinition{SystemKey: &key, Description: installEditorDescriptionV1, Managed: true}).
		UpdateColumn("description", installEditor.Description).Error; err != nil {
		return fmt.Errorf("update install editor description: %w", err)
	}
	return m.seedStandardRoles(ctx, db)
}

func (m *Migrations) seedStandardRoles(ctx context.Context, db *gorm.DB) error {
	client := authz.New(authz.Params{DB: db})
	for lastID := ""; ; {
		var ids []string
		if err := db.WithContext(ctx).Model(&app.Org{}).Where("id > ?", lastID).Order("id").Limit(100).Pluck("id", &ids).Error; err != nil {
			return fmt.Errorf("list orgs: %w", err)
		}
		if len(ids) == 0 {
			return nil
		}
		for _, id := range ids {
			err := client.EnsureStandardRoles(ctx, id)
			if errors.Is(err, authz.ErrStandardRoleDrift) {
				m.l.Warn("left drifted standard roles unchanged", zap.String("org_id", id), zap.Error(err))
				continue
			}
			if err != nil {
				return fmt.Errorf("seed org %s: %w", id, err)
			}
		}
		lastID = ids[len(ids)-1]
	}
}

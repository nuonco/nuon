package authz

import (
	"context"
	"errors"
	"fmt"
	"reflect"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/roles"
)

// ErrStandardRoleDrift reports a stored standard definition that no longer
// matches its code template.
var ErrStandardRoleDrift = errors.New("standard role requires an explicit data migration")

// EnsureStandardRoles seeds an org's standard role definitions from code templates.
// Drifted definitions are left untouched and reported after missing definitions
// are seeded. Changing or restoring them requires an explicit data migration.
func (c *Client) EnsureStandardRoles(ctx context.Context, orgID string) error {
	if orgID == "" {
		return fmt.Errorf("standard roles require an org")
	}
	var drift []error
	err := c.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Select("id").Clauses(clause.Locking{Strength: "UPDATE"}).Where(app.Org{ID: orgID}).Take(&app.Org{}).Error; err != nil {
			return err
		}
		for _, template := range roles.Definitions() {
			var stored int64
			if err := tx.Unscoped().Model(&app.RoleDefinition{}).Where(app.RoleDefinition{OrgID: orgID, SystemKey: &template.Key}).Count(&stored).Error; err != nil {
				return err
			}
			if stored != 0 {
				// Malformed JSON is skipped by FindRoleDefinitions and reported as drift.
				existing, err := app.FindRoleDefinitions(tx.Unscoped().Where(app.RoleDefinition{OrgID: orgID, SystemKey: &template.Key}))
				if err != nil {
					return err
				}
				if len(existing) == 0 || existing[0].DeletedAt != 0 || !existing[0].Managed || !reflect.DeepEqual(existing[0].Definition(), template) {
					drift = append(drift, fmt.Errorf("%w: %s", ErrStandardRoleDrift, template.Key))
				}
				continue
			}
			definition := app.RoleDefinition{OrgID: orgID, SystemKey: &template.Key, Title: template.Title,
				Description: template.Description, Permissions: template.Permissions, Scopes: template.Scopes, Managed: true, WorkloadOnly: template.WorkloadOnly}
			if err := tx.Create(&definition).Error; err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	return errors.Join(drift...)
}

func (c *Client) StandardRole(ctx context.Context, orgID string, key roles.Key) (*app.RoleDefinition, error) {
	if orgID == "" || key == "" {
		return nil, fmt.Errorf("standard role lookup requires an org and key")
	}
	var definition app.RoleDefinition
	if err := c.db.WithContext(ctx).Where(app.RoleDefinition{OrgID: orgID, SystemKey: &key}).Take(&definition).Error; err != nil {
		return nil, err
	}
	if err := definition.Validate(); err != nil {
		return nil, err
	}
	return &definition, nil
}

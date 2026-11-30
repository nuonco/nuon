package app

import (
	"encoding/json"
	"fmt"
	"time"

	"gorm.io/gorm"
	"gorm.io/plugin/soft_delete"

	"github.com/nuonco/nuon/pkg/generics"
	"github.com/nuonco/nuon/pkg/shortid/domains"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/roles"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/plugins/indexes"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/plugins/migrations"
)

// RoleDefinition is an org-owned set of permissions that bindings assign to accounts.
type RoleDefinition struct {
	ID    string `gorm:"primarykey;check:id_checker,char_length(id)=26" json:"id"`
	OrgID string `gorm:"not null" json:"org_id"`
	// SystemKey identifies the standard role template; nil denotes a custom role.
	SystemKey   *roles.Key                  `json:"system_key"`
	Title       string                      `gorm:"not null" json:"title"`
	Description string                      `gorm:"not null" json:"description"`
	Permissions []permissions.PermissionRef `gorm:"type:jsonb;serializer:json;not null" json:"permissions"`
	Scopes      []permissions.ResourceKind  `gorm:"type:jsonb;serializer:json;not null" json:"scopes"`
	// Managed marks a Nuon-maintained standard definition, updated through migrations.
	Managed bool `gorm:"not null" json:"managed"`
	// WorkloadOnly restricts assignment to workload service accounts.
	WorkloadOnly bool                  `gorm:"not null" json:"workload_only"`
	CreatedByID  string                `gorm:"default:null" json:"created_by_id,omitempty"`
	CreatedAt    time.Time             `gorm:"not null" json:"created_at"`
	UpdatedAt    time.Time             `gorm:"not null" json:"updated_at"`
	DeletedAt    soft_delete.DeletedAt `gorm:"not null;default:0" json:"-"`
}

func (r *RoleDefinition) Indexes(db *gorm.DB) []migrations.Index {
	return []migrations.Index{{
		Name: indexes.Name(db, r, "standard"), Columns: []string{"org_id", "system_key"},
		UniqueValue: generics.NewNullBool(true),
		Option:      "WHERE system_key IS NOT NULL",
	}}
}

func (r *RoleDefinition) Definition() roles.Role {
	var key roles.Key
	if r.SystemKey != nil {
		key = *r.SystemKey
	}
	return roles.Role{Key: key, Title: r.Title, Description: r.Description,
		Permissions: r.Permissions, Scopes: r.Scopes, WorkloadOnly: r.WorkloadOnly}
}

func (r *RoleDefinition) Validate() error {
	if err := r.ValidateIdentity(); err != nil {
		return err
	}
	catalog, err := permissions.DefaultCatalog()
	if err != nil {
		return err
	}
	return r.Definition().Validate(catalog)
}

func (r *RoleDefinition) ValidateIdentity() error {
	if r.OrgID == "" {
		return fmt.Errorf("role definition requires an org")
	}
	if !r.Managed {
		if r.SystemKey != nil {
			return fmt.Errorf("custom role definitions cannot claim a standard key")
		}
		if r.WorkloadOnly {
			return fmt.Errorf("custom role definitions cannot be workload-only")
		}
		return nil
	}
	if r.SystemKey == nil {
		return fmt.Errorf("managed role definition requires a standard key")
	}
	standard, err := roles.Lookup(*r.SystemKey)
	if err != nil {
		return err
	}
	if standard.WorkloadOnly != r.WorkloadOnly {
		return fmt.Errorf("standard role assignment eligibility cannot change")
	}
	return nil
}

func (r *RoleDefinition) BeforeCreate(tx *gorm.DB) error {
	if err := r.Validate(); err != nil {
		return err
	}
	if r.ID == "" {
		r.ID = domains.NewRoleID()
	}
	if r.CreatedByID == "" {
		r.CreatedByID = createdByIDFromContext(tx.Statement.Context)
	}
	return nil
}

func (r *RoleDefinition) BeforeUpdate(tx *gorm.DB) error {
	return fmt.Errorf("role definition updates require an explicit migration; customer editing is not supported")
}

func (r *RoleDefinition) BeforeDelete(tx *gorm.DB) error {
	return fmt.Errorf("role definitions cannot be deleted through account management")
}

// FindRoleDefinitions loads definitions, skipping rows with malformed permission
// or scope JSON so valid definitions remain usable. Database errors propagate.
func FindRoleDefinitions(db *gorm.DB) ([]RoleDefinition, error) {
	var rows []struct {
		RoleDefinition
		Permissions json.RawMessage `gorm:"column:permissions"`
		Scopes      json.RawMessage `gorm:"column:scopes"`
	}
	if err := db.Model(&RoleDefinition{}).Find(&rows).Error; err != nil {
		return nil, err
	}
	definitions := make([]RoleDefinition, 0, len(rows))
	for _, row := range rows {
		if err := json.Unmarshal(row.Permissions, &row.RoleDefinition.Permissions); err != nil {
			continue
		}
		if err := json.Unmarshal(row.Scopes, &row.RoleDefinition.Scopes); err != nil {
			continue
		}
		definitions = append(definitions, row.RoleDefinition)
	}
	return definitions, nil
}

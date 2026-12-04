package app

import (
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
	"gorm.io/plugin/soft_delete"

	"github.com/nuonco/nuon/pkg/generics"
	"github.com/nuonco/nuon/pkg/shortid/domains"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/plugins/indexes"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/plugins/migrations"
)

type BindingPrincipalType string
type BindingSource string

var ErrInvalidRoleBinding = errors.New("invalid role binding")

const (
	BindingPrincipalAccount BindingPrincipalType = "account"
	BindingSourceCustomer   BindingSource        = "customer"
	BindingSourceSystem     BindingSource        = "system"
	BindingSourceBackfill   BindingSource        = "backfill"
)

type RoleBinding struct {
	ID            string                   `gorm:"primarykey;check:id_checker,char_length(id)=26" json:"id"`
	CreatedByID   string                   `gorm:"default:null" json:"created_by_id,omitempty"`
	CreatedAt     time.Time                `gorm:"not null" json:"created_at"`
	UpdatedAt     time.Time                `gorm:"not null" json:"updated_at"`
	DeletedAt     soft_delete.DeletedAt    `gorm:"not null;default:0" json:"-"`
	OrgID         string                   `gorm:"not null" json:"org_id"`
	PrincipalType BindingPrincipalType     `gorm:"not null;check:role_bindings_principal_type,principal_type = 'account'" json:"principal_type"`
	PrincipalID   string                   `gorm:"not null" json:"principal_id"`
	RoleID        string                   `gorm:"not null" json:"role_id"`
	ScopeKind     permissions.ResourceKind `gorm:"not null" json:"scope_kind"`
	ScopeID       string                   `gorm:"not null" json:"scope_id"`
	Source        BindingSource            `gorm:"not null;check:role_bindings_source,source IN ('customer','system','backfill')" json:"source"`
	Role          *RoleDefinition          `gorm:"-" json:"role,omitempty"`
}

func (b *RoleBinding) Indexes(db *gorm.DB) []migrations.Index {
	return []migrations.Index{
		{
			// Uniqueness applies to live assignments; revoked rows remain as tombstones.
			Name:        indexes.Name(db, b, "live"),
			Columns:     []string{"org_id", "principal_type", "principal_id", "role_id", "scope_kind", "scope_id"},
			UniqueValue: generics.NewNullBool(true),
			Option:      "WHERE deleted_at = 0",
		},
		{
			Name:    indexes.Name(db, b, "principal"),
			Columns: []string{"principal_type", "principal_id", "org_id"},
		},
		{
			Name:    indexes.Name(db, b, "scope"),
			Columns: []string{"org_id", "scope_kind", "scope_id"},
		},
	}
}

func (b *RoleBinding) BeforeCreate(tx *gorm.DB) error {
	if b.ID == "" {
		b.ID = domains.NewRoleBindingID()
	}
	if b.CreatedByID == "" {
		b.CreatedByID = createdByIDFromContext(tx.Statement.Context)
	}
	return nil
}

func (b *RoleBinding) BeforeSave(tx *gorm.DB) error {
	_, err := b.ResolveRole(tx)
	return err
}

func (b *RoleBinding) ResolveRole(tx *gorm.DB) (*RoleDefinition, error) {
	role, err := b.ResolveRoleIdentity(tx)
	if err != nil {
		return nil, err
	}
	catalog, err := permissions.DefaultCatalog()
	if err != nil {
		return nil, err
	}
	if _, err := role.Definition().Compile(catalog, b.OrgID, permissions.BindingScope{Kind: b.ScopeKind, ID: b.ScopeID}); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidRoleBinding, err)
	}
	return role, nil
}

// ResolveRoleIdentity loads the org-owned definition and checks the binding's
// principal and assignment eligibility. ResolveRole also validates its permissions
// at the binding's scope.
func (b *RoleBinding) ResolveRoleIdentity(tx *gorm.DB) (*RoleDefinition, error) {
	if err := b.validateIdentity(); err != nil {
		return nil, err
	}
	query := tx.Session(&gorm.Session{NewDB: true}).Where(RoleDefinition{ID: b.RoleID, OrgID: b.OrgID})
	if tx.Statement.Unscoped {
		query = query.Unscoped()
	}
	definitions, err := FindRoleDefinitions(query)
	if err != nil {
		return nil, err
	}
	if len(definitions) == 0 {
		return nil, gorm.ErrRecordNotFound
	}
	role := definitions[0]
	if err := b.ValidateRoleIdentity(role); err != nil {
		return nil, err
	}
	return &role, nil
}

func (b *RoleBinding) ValidateRoleIdentity(role RoleDefinition) error {
	if err := b.validateIdentity(); err != nil {
		return err
	}
	if role.ID != b.RoleID || role.OrgID != b.OrgID {
		return fmt.Errorf("%w: role definition does not belong to binding", ErrInvalidRoleBinding)
	}
	if err := role.ValidateIdentity(); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidRoleBinding, err)
	}
	if role.WorkloadOnly && b.Source == BindingSourceCustomer {
		return fmt.Errorf("%w: workload role requires a system or backfill binding", ErrInvalidRoleBinding)
	}
	return nil
}

func (b *RoleBinding) validateIdentity() error {
	if b.PrincipalType != BindingPrincipalAccount || b.PrincipalID == "" {
		return fmt.Errorf("%w: account principal required", ErrInvalidRoleBinding)
	}
	if b.Source != BindingSourceCustomer && b.Source != BindingSourceSystem && b.Source != BindingSourceBackfill {
		return fmt.Errorf("%w: unsupported source %q", ErrInvalidRoleBinding, b.Source)
	}
	if b.OrgID == "" || b.RoleID == "" {
		return fmt.Errorf("%w: org and role definition required", ErrInvalidRoleBinding)
	}
	return nil
}

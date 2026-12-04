package app

import (
	"time"

	"gorm.io/gorm"

	"github.com/nuonco/nuon/pkg/shortid"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
)

type AccessBindingSnapshot struct {
	ID        string                   `json:"id"`
	RoleID    string                   `json:"role_id"`
	ScopeKind permissions.ResourceKind `json:"scope_kind"`
	ScopeID   string                   `json:"scope_id"`
	Source    BindingSource            `json:"source"`
}

type AccessAuditEvent struct {
	ID                string                  `gorm:"primarykey;check:id_checker,char_length(id)=26" json:"id"`
	CreatedAt         time.Time               `gorm:"not null" json:"created_at"`
	OrgID             string                  `gorm:"not null;index" json:"org_id"`
	AccountID         string                  `gorm:"not null;index" json:"account_id"`
	ActorAccountID    string                  `json:"actor_account_id"`
	ActorCredentialID string                  `json:"actor_credential_id"`
	TraceID           string                  `json:"trace_id"`
	Source            string                  `gorm:"not null" json:"source"`
	BeforeBindings    []AccessBindingSnapshot `gorm:"type:jsonb;serializer:json;not null" json:"before_bindings"`
	AfterBindings     []AccessBindingSnapshot `gorm:"type:jsonb;serializer:json;not null" json:"after_bindings"`
	BeforeFingerprint string                  `gorm:"not null" json:"before_fingerprint"`
	AfterFingerprint  string                  `gorm:"not null" json:"after_fingerprint"`
	CatalogRevision   string                  `gorm:"not null" json:"catalog_revision"`
}

func (e *AccessAuditEvent) BeforeCreate(tx *gorm.DB) error {
	if e.ID == "" {
		e.ID = shortid.NewNanoID("aae")
	}
	return nil
}

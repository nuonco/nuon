package app

import (
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/pkg/shortid/domains"
)

type InstallInputSnapshot struct {
	ID        string    `gorm:"primarykey;check:id_checker,char_length(id)=26" json:"id,omitzero" temporaljson:"id,omitzero,omitempty"`
	CreatedAt time.Time `json:"created_at,omitzero" gorm:"notnull" temporaljson:"created_at,omitzero,omitempty"`
	UpdatedAt time.Time `json:"updated_at,omitzero" gorm:"notnull" temporaljson:"updated_at,omitzero,omitempty"`

	OrgID string `json:"org_id,omitzero" gorm:"notnull" swaggerignore:"true" temporaljson:"org_id,omitzero,omitempty"`

	InstallID string        `json:"install_id,omitzero" gorm:"notnull;uniqueIndex:idx_install_input_snapshots_install_digest" temporaljson:"install_id,omitzero,omitempty"`
	Digest    string        `json:"digest,omitzero" gorm:"notnull;uniqueIndex:idx_install_input_snapshots_install_digest" temporaljson:"digest,omitzero,omitempty"`
	Values    pgtype.Hstore `json:"values,omitzero" gorm:"type:hstore" swaggertype:"object,string" temporaljson:"values,omitzero,omitempty"`
}

func (s *InstallInputSnapshot) BeforeCreate(tx *gorm.DB) error {
	if s.ID == "" {
		s.ID = domains.NewInstallInputSnapshotID()
	}
	return nil
}

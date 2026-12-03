package app

import (
	"time"

	"github.com/nuonco/nuon/pkg/types/state"
)

type InstallOutputSnapshot struct {
	RunnerJobID string `gorm:"primaryKey"`
	CreatedAt   time.Time
	OrgID       string                       `gorm:"not null"`
	InstallID   string                       `gorm:"not null;index:idx_install_output_snapshots_owner,priority:1"`
	OwnerID     string                       `gorm:"not null;index:idx_install_output_snapshots_owner,priority:2"`
	OwnerType   string                       `gorm:"not null"`
	Values      map[string]state.OutputValue `gorm:"type:jsonb;serializer:json"`
}

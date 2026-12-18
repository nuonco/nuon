package app

import "time"

type InstallReconcileFreeze struct {
	ID             string                    `gorm:"primaryKey" json:"id"`
	OrgID          string                    `gorm:"not null" json:"-"`
	InstallID      string                    `gorm:"not null;index;uniqueIndex:idx_active_install_freeze,where:released_at IS NULL" json:"-"`
	ResourceID     string                    `gorm:"not null;uniqueIndex:idx_active_install_freeze,where:released_at IS NULL" json:"resource_id"`
	ResourceName   string                    `json:"resource_name"`
	Revisions      []ReconcileFreezeRevision `gorm:"type:jsonb;serializer:json" json:"revisions"`
	ReleasedAt     *time.Time                `json:"released_at,omitempty"`
	ReleasedByID   string                    `json:"released_by_id,omitempty"`
	Scope          string                    `gorm:"not null" json:"scope" enums:"resource,dependents,both"`
	Reason         string                    `json:"reason,omitempty"`
	Reminder       string                    `json:"reminder,omitempty"`
	ExpiresAt      *time.Time                `gorm:"index:idx_due_freezes,where:released_at IS NULL AND expires_at IS NOT NULL" json:"expires_at,omitempty"`
	Expired        bool                      `json:"expired,omitempty"`
	RecheckPending bool                      `gorm:"index:idx_freeze_recheck,where:recheck_pending = true" json:"-"`
	CreatedByID    string                    `gorm:"not null" json:"created_by_id"`
	CreatedAt      time.Time                 `json:"created_at"`
	Install        *Install                  `gorm:"constraint:OnDelete:CASCADE;" json:"-"`
}

type ReconcileFreezeRevision struct {
	Scope     string     `json:"scope"`
	Reason    string     `json:"reason,omitempty"`
	Reminder  string     `json:"reminder,omitempty"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
	ActorID   string     `json:"actor_id"`
	At        time.Time  `json:"at"`
}

package app

import "time"

type InstallDriftObservation struct {
	OrgID          string  `gorm:"primaryKey"`
	InstallID      string  `gorm:"primaryKey"`
	Install        Install `gorm:"constraint:OnDelete:CASCADE;" json:"-"`
	ResourceID     string  `gorm:"primaryKey"`
	SourceVersion  string  `gorm:"not null"`
	ObservedAt     time.Time
	InputsState    string
	ChangedInputs  []byte `gorm:"type:jsonb"`
	OutputsState   string
	ChangedOutputs []byte `gorm:"type:jsonb"`
}

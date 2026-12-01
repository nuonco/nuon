package app

import "time"

type InstallDriftRefresh struct {
	InstallID       string  `gorm:"primaryKey"`
	Install         Install `gorm:"constraint:OnDelete:CASCADE;" json:"-"`
	Revision        int64   `gorm:"not null;default:0"`
	ObservedVersion string  `gorm:"not null;default:''"`
	NextAttemptAt   time.Time
	Attempts        int `gorm:"not null;default:0"`
}

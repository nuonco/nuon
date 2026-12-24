package app

import (
	"time"

	"gorm.io/gorm"

	"github.com/nuonco/nuon/pkg/shortid/domains"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/plugins/indexes"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/plugins/migrations"
)

type OrgSignupOfferStatus string

const (
	OrgSignupOfferStatusPending    OrgSignupOfferStatus = "pending"
	OrgSignupOfferStatusAccepted   OrgSignupOfferStatus = "accepted"
	OrgSignupOfferStatusSuperseded OrgSignupOfferStatus = "superseded"
)

type OrgSignupOffer struct {
	ID        string    `gorm:"primarykey;check:id_checker,char_length(id)=26" json:"id"`
	CreatedAt time.Time `gorm:"not null" json:"created_at"`
	UpdatedAt time.Time `gorm:"not null" json:"updated_at"`

	AccountID string  `gorm:"not null;index:idx_org_signup_offer_account_org,unique" json:"account_id"`
	Account   Account `gorm:"constraint:OnDelete:CASCADE" faker:"-" json:"-"`
	OrgID     string  `gorm:"not null;index:idx_org_signup_offer_account_org,unique" json:"org_id"`
	Org       Org     `gorm:"constraint:OnDelete:CASCADE" faker:"-" json:"-"`

	IdentityProviderID string               `gorm:"not null" json:"identity_provider_id"`
	Status             OrgSignupOfferStatus `gorm:"not null" json:"status"`
}

func (o *OrgSignupOffer) Indexes(db *gorm.DB) []migrations.Index {
	return []migrations.Index{{
		Name:    indexes.Name(db, &OrgSignupOffer{}, "org_id"),
		Columns: []string{"org_id"},
	}}
}

func (o *OrgSignupOffer) BeforeCreate(tx *gorm.DB) error {
	if o.ID == "" {
		o.ID = domains.NewOrgSignupOfferID()
	}
	return nil
}

package app

import (
	"database/sql"
	"time"

	"github.com/lib/pq"
	"gorm.io/gorm"
	"gorm.io/plugin/soft_delete"

	"github.com/nuonco/nuon/pkg/shortid/domains"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/plugins/indexes"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/plugins/migrations"
)

type AWSMarketplaceListingStatus string

const (
	AWSMarketplaceListingStatusCreating       AWSMarketplaceListingStatus = "creating"
	AWSMarketplaceListingStatusLimited        AWSMarketplaceListingStatus = "limited"
	AWSMarketplaceListingStatusUpdating       AWSMarketplaceListingStatus = "updating"
	AWSMarketplaceListingStatusAwaitingReview AWSMarketplaceListingStatus = "awaiting_review"
	AWSMarketplaceListingStatusPublic         AWSMarketplaceListingStatus = "public"
	AWSMarketplaceListingStatusFailed         AWSMarketplaceListingStatus = "failed"
)

// AppAWSMarketplaceListing is the SaaS product Nuon created for an app from its
// aws_marketplace.listing config. AWS assigns the product ID, so it lives here
// rather than in the config, and sync copies it onto each config version.
type AppAWSMarketplaceListing struct {
	ID          string                `gorm:"primarykey;check:id_checker,char_length(id)=26" json:"id,omitzero" temporaljson:"id,omitzero,omitempty"`
	CreatedByID string                `json:"created_by_id,omitzero" gorm:"not null;default:null" temporaljson:"created_by_id,omitzero,omitempty"`
	CreatedBy   Account               `json:"-" temporaljson:"created_by,omitzero,omitempty"`
	CreatedAt   time.Time             `json:"created_at,omitzero" temporaljson:"created_at,omitzero,omitempty"`
	UpdatedAt   time.Time             `json:"updated_at,omitzero" temporaljson:"updated_at,omitzero,omitempty"`
	DeletedAt   soft_delete.DeletedAt `json:"-" temporaljson:"deleted_at,omitzero,omitempty"`

	OrgID string `json:"org_id,omitzero" gorm:"notnull;default null" temporaljson:"org_id,omitzero,omitempty"`
	Org   Org    `faker:"-" json:"-" temporaljson:"org,omitzero,omitempty"`

	AppID string `json:"app_id,omitzero" gorm:"notnull;default null" temporaljson:"app_id,omitzero,omitempty"`

	SaaSProductID               string `json:"saas_product_id,omitempty" gorm:"column:saas_product_id;default null" temporaljson:"saas_product_id,omitempty"`
	OfferID                     string `json:"offer_id,omitempty" gorm:"default null" temporaljson:"offer_id,omitempty"`
	PublicDeliveryOptionID      string `json:"public_delivery_option_id,omitempty" gorm:"default null" temporaljson:"public_delivery_option_id,omitempty"`
	QuickLaunchDeliveryOptionID string `json:"quick_launch_delivery_option_id,omitempty" gorm:"default null" temporaljson:"quick_launch_delivery_option_id,omitempty"`

	Status            AWSMarketplaceListingStatus `json:"status" gorm:"notnull;default null" swaggertype:"string" temporaljson:"status,omitempty"`
	StatusDescription string                      `json:"status_description,omitempty" gorm:"default null" temporaljson:"status_description,omitempty"`
	CreateChangeSetID string                      `json:"create_change_set_id,omitempty" gorm:"default null" temporaljson:"create_change_set_id,omitempty"`
	PublishRequested  bool                        `json:"publish_requested" gorm:"default false" temporaljson:"publish_requested,omitempty"`

	// AppliedLogoURL and AppliedEULA are the values last submitted. AWS copies
	// logos and custom EULAs into its own storage, so drift is checked against
	// these instead of the live URLs.
	AppliedLogoURL string `json:"applied_logo_url,omitempty" gorm:"default null" temporaljson:"applied_logo_url,omitempty"`
	AppliedEULA    string `json:"applied_eula,omitempty" gorm:"column:applied_eula;default null" temporaljson:"applied_eula,omitempty"`
	// AppliedAllowlist is the product allowlist last submitted. AWS adds its own
	// accounts to the product targeting, so only these accounts are compared.
	AppliedAllowlist pq.StringArray `json:"applied_allowlist,omitempty" gorm:"type:text[]" swaggertype:"array,string" temporaljson:"applied_allowlist,omitempty"`
}

func (a *AppAWSMarketplaceListing) Indexes(db *gorm.DB) []migrations.Index {
	return []migrations.Index{
		{
			Name:        indexes.Name(db, &AppAWSMarketplaceListing{}, "app_id"),
			Columns:     []string{"app_id", "deleted_at"},
			UniqueValue: sql.NullBool{Bool: true, Valid: true},
		},
	}
}

func (a *AppAWSMarketplaceListing) BeforeCreate(tx *gorm.DB) error {
	if a.ID == "" {
		a.ID = domains.NewAWSMarketplaceListingID()
	}
	if a.CreatedByID == "" {
		a.CreatedByID = createdByIDFromContext(tx.Statement.Context)
	}
	if a.OrgID == "" {
		a.OrgID = orgIDFromContext(tx.Statement.Context)
	}
	return nil
}

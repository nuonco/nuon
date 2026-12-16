package app

import (
	"time"

	"gorm.io/gorm"
	"gorm.io/plugin/soft_delete"

	"github.com/nuonco/nuon/pkg/shortid/domains"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/plugins/indexes"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/plugins/migrations"
)

type AWSMarketplaceTemplateRevisionStatus string

const (
	AWSMarketplaceTemplateRevisionStatusPending  AWSMarketplaceTemplateRevisionStatus = "pending"
	AWSMarketplaceTemplateRevisionStatusLive     AWSMarketplaceTemplateRevisionStatus = "live"
	AWSMarketplaceTemplateRevisionStatusFailed   AWSMarketplaceTemplateRevisionStatus = "failed"
	AWSMarketplaceTemplateRevisionStatusRetiring AWSMarketplaceTemplateRevisionStatus = "retiring"
	AWSMarketplaceTemplateRevisionStatusRetired  AWSMarketplaceTemplateRevisionStatus = "retired"
)

type AppAWSMarketplaceTemplateRevision struct {
	ID          string                `gorm:"primarykey;check:id_checker,char_length(id)=26" json:"id,omitzero" temporaljson:"id,omitzero,omitempty"`
	CreatedByID string                `json:"created_by_id,omitzero" gorm:"not null;default:null" temporaljson:"created_by_id,omitzero,omitempty"`
	CreatedBy   Account               `json:"-" temporaljson:"created_by,omitzero,omitempty"`
	CreatedAt   time.Time             `json:"created_at,omitzero" temporaljson:"created_at,omitzero,omitempty"`
	UpdatedAt   time.Time             `json:"updated_at,omitzero" temporaljson:"updated_at,omitzero,omitempty"`
	DeletedAt   soft_delete.DeletedAt `json:"-" temporaljson:"deleted_at,omitzero,omitempty"`

	OrgID string `json:"org_id,omitzero" gorm:"notnull;default null" temporaljson:"org_id,omitzero,omitempty"`
	Org   Org    `faker:"-" json:"-" temporaljson:"org,omitzero,omitempty"`

	AppID       string `json:"app_id,omitzero" gorm:"notnull;default null" temporaljson:"app_id,omitzero,omitempty"`
	AppConfigID string `json:"app_config_id,omitempty" gorm:"default null" temporaljson:"app_config_id,omitempty"`

	SaaSProductID    string `json:"saas_product_id,omitempty" gorm:"column:saas_product_id;default null" temporaljson:"saas_product_id,omitempty"`
	DeliveryOptionID string `json:"delivery_option_id,omitempty" gorm:"default null" temporaljson:"delivery_option_id,omitempty"`

	Title                  string `json:"title" gorm:"notnull;default null" temporaljson:"title,omitempty"`
	PackageHash            string `json:"package_hash,omitempty" gorm:"default null" temporaljson:"package_hash,omitempty"`
	KeyPrefix              string `json:"key_prefix,omitempty" gorm:"default null" temporaljson:"key_prefix,omitempty"`
	TemplateURL            string `json:"template_url,omitempty" gorm:"default null" temporaljson:"template_url,omitempty"`
	MarketplaceTemplateURL string `json:"marketplace_template_url,omitempty" gorm:"default null" temporaljson:"marketplace_template_url,omitempty"`

	ChangeSetID       string     `json:"change_set_id,omitempty" gorm:"default null" temporaljson:"change_set_id,omitempty"`
	RetireChangeSetID string     `json:"retire_change_set_id,omitempty" gorm:"default null" temporaljson:"retire_change_set_id,omitempty"`
	RetiredAt         *time.Time `json:"retired_at,omitempty" gorm:"default null" temporaljson:"retired_at,omitempty"`

	Status       AWSMarketplaceTemplateRevisionStatus `json:"status" gorm:"-" swaggertype:"string" temporaljson:"-"`
	Newest       bool                                 `json:"newest" gorm:"-" temporaljson:"-"`
	InstallCount int                                  `json:"install_count" gorm:"-" temporaljson:"-"`
}

func (a *AppAWSMarketplaceTemplateRevision) Indexes(db *gorm.DB) []migrations.Index {
	return []migrations.Index{
		{
			Name:    indexes.Name(db, &AppAWSMarketplaceTemplateRevision{}, "org_app_created_id"),
			Columns: []string{"org_id", "app_id", "created_at DESC", "id DESC"},
		},
	}
}

func (a *AppAWSMarketplaceTemplateRevision) BeforeCreate(tx *gorm.DB) error {
	if a.ID == "" {
		a.ID = domains.NewAWSMarketplaceTemplateRevisionID()
	}
	if a.CreatedByID == "" {
		a.CreatedByID = createdByIDFromContext(tx.Statement.Context)
	}
	if a.OrgID == "" {
		a.OrgID = orgIDFromContext(tx.Statement.Context)
	}
	return nil
}

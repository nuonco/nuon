package app

import (
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/plugin/soft_delete"

	"github.com/nuonco/nuon/pkg/shortid/domains"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/plugins/indexes"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/plugins/migrations"
)

const AWSMarketplaceRunnerRepositoryLeaf = "runner"

// AppAWSMarketplaceRunnerImage records a runner image the seller copied into
// their own AWS Marketplace container product. The newest one is the runner
// image of the app's Marketplace installs.
type AppAWSMarketplaceRunnerImage struct {
	ID          string                `gorm:"primarykey;check:id_checker,char_length(id)=26" json:"id,omitzero" temporaljson:"id,omitzero,omitempty"`
	CreatedByID string                `json:"created_by_id,omitzero" gorm:"not null;default:null" temporaljson:"created_by_id,omitzero,omitempty"`
	CreatedBy   Account               `json:"-" temporaljson:"created_by,omitzero,omitempty"`
	CreatedAt   time.Time             `json:"created_at,omitzero" temporaljson:"created_at,omitzero,omitempty"`
	UpdatedAt   time.Time             `json:"updated_at,omitzero" temporaljson:"updated_at,omitzero,omitempty"`
	DeletedAt   soft_delete.DeletedAt `json:"-" temporaljson:"deleted_at,omitzero,omitempty"`

	OrgID string `json:"org_id,omitzero" gorm:"notnull;default null" temporaljson:"org_id,omitzero,omitempty"`
	Org   Org    `faker:"-" json:"-" temporaljson:"org,omitzero,omitempty"`

	AppID string `json:"app_id,omitzero" gorm:"notnull;default null" temporaljson:"app_id,omitzero,omitempty"`

	Repository   string `json:"repository" gorm:"notnull;default null" temporaljson:"repository,omitempty"`
	Tag          string `json:"tag" gorm:"notnull;default null" temporaljson:"tag,omitempty"`
	Digest       string `json:"digest" gorm:"notnull;default null" temporaljson:"digest,omitempty"`
	SourceImage  string `json:"source_image,omitempty" gorm:"default null" temporaljson:"source_image,omitempty"`
	SourceDigest string `json:"source_digest,omitempty" gorm:"default null" temporaljson:"source_digest,omitempty"`
}

func (a *AppAWSMarketplaceRunnerImage) Indexes(db *gorm.DB) []migrations.Index {
	return []migrations.Index{
		{
			Name:    indexes.Name(db, &AppAWSMarketplaceRunnerImage{}, "org_app_created_id"),
			Columns: []string{"org_id", "app_id", "created_at DESC", "id DESC"},
		},
	}
}

func (a *AppAWSMarketplaceRunnerImage) BeforeCreate(tx *gorm.DB) error {
	if a.ID == "" {
		a.ID = domains.NewAWSMarketplaceRunnerImageID()
	}
	if a.CreatedByID == "" {
		a.CreatedByID = createdByIDFromContext(tx.Statement.Context)
	}
	if a.OrgID == "" {
		a.OrgID = orgIDFromContext(tx.Statement.Context)
	}
	return nil
}

// MarketplaceRunnerRepository is where a seller's runner copy lives by default.
func MarketplaceRunnerRepository(repositoryPrefix string) string {
	prefix := strings.Trim(strings.TrimSpace(repositoryPrefix), "/")
	if prefix == "" {
		return ""
	}
	return AWSMarketplaceECRDomain + "/" + prefix + "/" + AWSMarketplaceRunnerRepositoryLeaf
}

// IsAWSMarketplaceImage reports whether an image URL is in the AWS Marketplace registry.
func IsAWSMarketplaceImage(imageURL string) bool {
	return strings.HasPrefix(imageURL, AWSMarketplaceECRDomain+"/")
}

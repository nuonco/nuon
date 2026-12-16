package app

import (
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/lib/pq"
	"gorm.io/gorm"
	"gorm.io/plugin/soft_delete"

	"github.com/nuonco/nuon/pkg/shortid/domains"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/plugins/indexes"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/plugins/migrations"
)

type AWSMarketplaceChangeSetKind string

const (
	AWSMarketplaceChangeSetKindQuickLaunchTemplate AWSMarketplaceChangeSetKind = "quick_launch_template"
	AWSMarketplaceChangeSetKindQuickLaunchRetire   AWSMarketplaceChangeSetKind = "quick_launch_retire"
	AWSMarketplaceChangeSetKindContainerVersion    AWSMarketplaceChangeSetKind = "container_version"
	AWSMarketplaceChangeSetKindFulfillmentURL      AWSMarketplaceChangeSetKind = "fulfillment_url"
	AWSMarketplaceChangeSetKindListingCreate       AWSMarketplaceChangeSetKind = "listing_create"
	AWSMarketplaceChangeSetKindListingUpdate       AWSMarketplaceChangeSetKind = "listing_update"
	AWSMarketplaceChangeSetKindListingPublish      AWSMarketplaceChangeSetKind = "listing_publish"
)

func (k AWSMarketplaceChangeSetKind) IsListing() bool {
	switch k {
	case AWSMarketplaceChangeSetKindListingCreate, AWSMarketplaceChangeSetKindListingUpdate, AWSMarketplaceChangeSetKindListingPublish:
		return true
	}
	return false
}

type AWSMarketplaceChangeSetStatus string

const (
	AWSMarketplaceChangeSetStatusPreparing AWSMarketplaceChangeSetStatus = "preparing"
	AWSMarketplaceChangeSetStatusApplying  AWSMarketplaceChangeSetStatus = "applying"
	AWSMarketplaceChangeSetStatusSucceeded AWSMarketplaceChangeSetStatus = "succeeded"
	AWSMarketplaceChangeSetStatusFailed    AWSMarketplaceChangeSetStatus = "failed"
	AWSMarketplaceChangeSetStatusCancelled AWSMarketplaceChangeSetStatus = "cancelled"
)

func AWSMarketplaceChangeSetStatusFromAWS(status string) AWSMarketplaceChangeSetStatus {
	return AWSMarketplaceChangeSetStatus(strings.ToLower(status))
}

func (s AWSMarketplaceChangeSetStatus) Terminal() bool {
	switch s {
	case AWSMarketplaceChangeSetStatusSucceeded, AWSMarketplaceChangeSetStatusFailed, AWSMarketplaceChangeSetStatusCancelled:
		return true
	}
	return false
}

// AWSMarketplaceFinding is one reason AWS Marketplace gave for failing a change
// set. Scan failures are expanded from the report AWS links to, one finding per
// report item.
type AWSMarketplaceFinding struct {
	Code       string   `json:"code"`
	Message    string   `json:"message"`
	LogicalIDs []string `json:"logical_ids,omitempty"`
}

type AWSMarketplaceFindings []AWSMarketplaceFinding

func (f *AWSMarketplaceFindings) Scan(value any) error {
	if value == nil {
		return nil
	}
	bytes, ok := value.([]byte)
	if !ok {
		return fmt.Errorf("cannot scan %T into AWSMarketplaceFindings", value)
	}
	if len(bytes) == 0 {
		return nil
	}
	return json.Unmarshal(bytes, f)
}

func (f AWSMarketplaceFindings) Value() (driver.Value, error) {
	if f == nil {
		return []byte("[]"), nil
	}
	return json.Marshal(f)
}

// AppAWSMarketplaceChangeSet records a change set Nuon started on one of the
// app's AWS Marketplace products, so its progress and failures stay visible
// after the request that started it returns.
type AppAWSMarketplaceChangeSet struct {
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

	ChangeSetID string                      `json:"change_set_id" gorm:"notnull;default null" temporaljson:"change_set_id,omitempty"`
	Name        string                      `json:"name,omitempty" gorm:"default null" temporaljson:"name,omitempty"`
	EntityID    string                      `json:"entity_id" gorm:"notnull;default null" temporaljson:"entity_id,omitempty"`
	Kind        AWSMarketplaceChangeSetKind `json:"kind" gorm:"notnull;default null" swaggertype:"string" temporaljson:"kind,omitempty"`

	PackageHash    string `json:"package_hash,omitempty" gorm:"default null" temporaljson:"package_hash,omitempty"`
	TemplateURL    string `json:"template_url,omitempty" gorm:"default null" temporaljson:"template_url,omitempty"`
	FulfillmentURL string `json:"fulfillment_url,omitempty" gorm:"default null" temporaljson:"fulfillment_url,omitempty"`
	LaunchURL      string `json:"launch_url,omitempty" gorm:"default null" temporaljson:"launch_url,omitempty"`
	Version        string `json:"version,omitempty" gorm:"default null" temporaljson:"version,omitempty"`

	Status             AWSMarketplaceChangeSetStatus `json:"status" gorm:"notnull;default null" swaggertype:"string" temporaljson:"status,omitempty"`
	FailureCode        string                        `json:"failure_code,omitempty" gorm:"default null" temporaljson:"failure_code,omitempty"`
	FailureDescription string                        `json:"failure_description,omitempty" gorm:"default null" temporaljson:"failure_description,omitempty"`
	Findings           AWSMarketplaceFindings        `json:"findings,omitempty" gorm:"type:jsonb" temporaljson:"findings,omitempty"`
	ReportURL          string                        `json:"report_url,omitempty" gorm:"default null" temporaljson:"report_url,omitempty"`

	RefreshedAt *time.Time `json:"refreshed_at,omitempty" temporaljson:"refreshed_at,omitempty"`
	FinishedAt  *time.Time `json:"finished_at,omitempty" temporaljson:"finished_at,omitempty"`

	// WorkerPolledAt is when a listing reconcile last polled the change set.
	// RefreshedAt also moves on API reads, so only this tells whether the
	// reconcile watching the change set is still alive.
	WorkerPolledAt *time.Time `json:"-" gorm:"default null" temporaljson:"worker_polled_at,omitempty"`
	// SettledAt is when the outcome of a finished listing change set was
	// recorded on the listing, whoever saw it finish.
	SettledAt *time.Time `json:"-" gorm:"default null" temporaljson:"settled_at,omitempty"`

	// AppliedLogoURL, AppliedEULA and AppliedAllowlist are the listing values a
	// listing update submits. They reach the listing only once AWS applies it.
	AppliedLogoURL   string         `json:"-" gorm:"default null" temporaljson:"applied_logo_url,omitempty"`
	AppliedEULA      string         `json:"-" gorm:"column:applied_eula;default null" temporaljson:"applied_eula,omitempty"`
	AppliedAllowlist pq.StringArray `json:"-" gorm:"type:text[]" swaggerignore:"true" temporaljson:"applied_allowlist,omitempty"`
}

func (a *AppAWSMarketplaceChangeSet) Indexes(db *gorm.DB) []migrations.Index {
	return []migrations.Index{
		{
			Name:    indexes.Name(db, &AppAWSMarketplaceChangeSet{}, "org_app_created_id"),
			Columns: []string{"org_id", "app_id", "created_at DESC", "id DESC"},
		},
		{
			Name:        indexes.Name(db, &AppAWSMarketplaceChangeSet{}, "change_set_id"),
			Columns:     []string{"org_id", "change_set_id", "deleted_at"},
			UniqueValue: sql.NullBool{Bool: true, Valid: true},
		},
	}
}

func (a *AppAWSMarketplaceChangeSet) BeforeCreate(tx *gorm.DB) error {
	if a.ID == "" {
		a.ID = domains.NewAWSMarketplaceChangeSetID()
	}
	if a.CreatedByID == "" {
		a.CreatedByID = createdByIDFromContext(tx.Statement.Context)
	}
	if a.OrgID == "" {
		a.OrgID = orgIDFromContext(tx.Statement.Context)
	}
	if a.Findings == nil {
		a.Findings = AWSMarketplaceFindings{}
	}
	return nil
}

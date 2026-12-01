package app

import (
	"time"

	"gorm.io/gorm"
	"gorm.io/plugin/soft_delete"

	"github.com/nuonco/nuon/pkg/shortid/domains"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/plugins/indexes"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/plugins/migrations"
)

// AppStackTemplateParameterSource names where a shared stack template's parameter
// value comes from at install time.
type AppStackTemplateParameterSource string

const (
	AppStackTemplateParameterSourceInstall   AppStackTemplateParameterSource = "install"
	AppStackTemplateParameterSourceRunner    AppStackTemplateParameterSource = "runner"
	AppStackTemplateParameterSourcePhoneHome AppStackTemplateParameterSource = "phone_home"
	AppStackTemplateParameterSourceConfig    AppStackTemplateParameterSource = "config"
)

// AppStackTemplateStatusSkipped is the one AppStackTemplate status not already in the
// shared Status enum. For queued/in-progress/success/error (matching the dashboard-ui
// fixture contract's TStackTemplateRowStatus), use the existing StatusQueued,
// StatusInProgress, StatusSuccess and StatusError directly — declaring AppStackTemplate
// specific aliases for them would duplicate values in the generated Status enum.
const AppStackTemplateStatusSkipped Status = "skipped"

// AppStackTemplateParameter describes one parameter the rendered template declares
// (CloudFormation Parameters / ARM parameters), and where an install supplies its
// value from.
type AppStackTemplateParameter struct {
	Name   string                          `json:"name" temporaljson:"name,omitempty"`
	Type   string                          `json:"type" temporaljson:"type,omitempty"`
	Secret bool                            `json:"secret" temporaljson:"secret,omitempty"`
	Source AppStackTemplateParameterSource `json:"source" temporaljson:"source,omitempty"`
}

// AppStackTemplate is the parametrized Install Stack template rendered once per app
// version (app config) during an App Branch run, and reused by every install that
// tracks the branch and is on that app version.
//
// Exactly one of (Contents/Checksum/StorageBucketKey/TemplateURL) or SkipReason is
// set for a template whose Status is terminal (success or skipped): a successful
// render never carries a skip reason, and a skipped row never carries template bytes.
type AppStackTemplate struct {
	ID          string                `gorm:"primary_key;check:id_checker,char_length(id)=26" json:"id,omitzero" temporaljson:"id,omitzero,omitempty"`
	CreatedByID string                `json:"created_by_id,omitzero" gorm:"not null;default:null" temporaljson:"created_by_id,omitzero,omitempty"`
	CreatedBy   Account               `json:"created_by,omitzero" temporaljson:"created_by,omitzero,omitempty"`
	CreatedAt   time.Time             `json:"created_at,omitzero" gorm:"notnull" temporaljson:"created_at,omitzero,omitempty"`
	UpdatedAt   time.Time             `json:"updated_at,omitzero" gorm:"notnull" temporaljson:"updated_at,omitzero,omitempty"`
	DeletedAt   soft_delete.DeletedAt `gorm:"index" json:"-" temporaljson:"deleted_at,omitzero,omitempty"`

	// used for RLS
	OrgID string `json:"org_id,omitzero" gorm:"notnull" swaggerignore:"true" temporaljson:"org_id,omitzero,omitempty"`
	Org   Org    `json:"-" faker:"-" temporaljson:"org,omitzero,omitempty"`

	AppID       string    `json:"-" gorm:"notnull" temporaljson:"app_id,omitzero,omitempty"`
	App         App       `json:"-" temporaljson:"app,omitzero,omitempty"`
	AppConfigID string    `json:"app_config_id,omitzero" gorm:"notnull" temporaljson:"app_config_id,omitzero,omitempty"`
	AppConfig   AppConfig `json:"-" temporaljson:"app_config,omitzero,omitempty"`

	AppBranchRunID string        `json:"app_branch_run_id,omitzero" gorm:"notnull" temporaljson:"app_branch_run_id,omitzero,omitempty"`
	AppBranchRun   *AppBranchRun `json:"-" temporaljson:"app_branch_run,omitzero,omitempty"`

	Platform CloudPlatform `json:"platform,omitzero" gorm:"notnull" swaggertype:"string" temporaljson:"platform,omitzero,omitempty"`

	Status CompositeStatus `json:"-" gorm:"type:jsonb" temporaljson:"status,omitzero,omitempty"`

	// StatusValue and StatusDescription are read-only projections of Status, filled in
	// AfterQuery, so the API returns a flat status string.
	StatusValue       Status `json:"status,omitzero" gorm:"-" swaggertype:"string" temporaljson:"-"`
	StatusDescription string `json:"status_description,omitzero" gorm:"-" temporaljson:"-"`

	// SkipReason is set only when Status is AppStackTemplateStatusSkipped: it names
	// the field or condition that blocked parametrization. Empty for every other status.
	SkipReason string `json:"skip_reason,omitempty" temporaljson:"skip_reason,omitzero,omitempty"`

	// Contents is the rendered template bytes (CloudFormation/ARM JSON). Empty for
	// GCP, which has only the Terraform envelope, and empty whenever SkipReason is set.
	// Served through DownloadURL rather than inline.
	Contents []byte `json:"-" gorm:"type:jsonb" temporaljson:"contents,omitzero,omitempty"`
	Checksum string `json:"checksum,omitempty" temporaljson:"checksum,omitzero,omitempty"`

	// StorageBucketKey is where Contents is uploaded in the template storage bucket.
	StorageBucketKey string `json:"-" temporaljson:"storage_bucket_key,omitzero,omitempty"`

	// TemplateURL is the public CloudFormation/ARM template URL. Unset for GCP.
	TemplateURL string `json:"template_url,omitempty" temporaljson:"template_url,omitzero,omitempty"`

	// TerraformContents is the Terraform tfvars envelope for the fixed GCP and AWS
	// Terraform modules, in the same format gcp.Render and aws.Render produce.
	TerraformContents []byte `json:"-" gorm:"type:jsonb" temporaljson:"terraform_contents,omitzero,omitempty"`
	TerraformChecksum string `json:"terraform_checksum,omitzero" temporaljson:"terraform_checksum,omitzero,omitempty"`

	// Parameters is the parameter schema the rendered template declares. Empty
	// whenever SkipReason is set.
	Parameters []AppStackTemplateParameter `json:"parameters" gorm:"type:jsonb;serializer:json" swaggertype:"array,object" temporaljson:"parameters,omitzero,omitempty"`

	// DownloadURL is filled in at response time (not persisted) from TemplateURL /
	// StorageBucketKey, matching the fixture contract's download_url.
	DownloadURL string `json:"download_url,omitempty" gorm:"-" temporaljson:"-"`
}

func (a *AppStackTemplate) Indexes(db *gorm.DB) []migrations.Index {
	return []migrations.Index{
		{
			Name: indexes.Name(db, &AppStackTemplate{}, "org_id"),
			Columns: []string{
				"org_id",
			},
		},
		{
			Name: indexes.Name(db, &AppStackTemplate{}, "app_id"),
			Columns: []string{
				"app_id",
			},
		},
		{
			Name: indexes.Name(db, &AppStackTemplate{}, "app_config_id"),
			Columns: []string{
				"app_config_id",
			},
		},
		{
			Name: indexes.Name(db, &AppStackTemplate{}, "app_branch_run_id"),
			Columns: []string{
				"app_branch_run_id",
			},
		},
	}
}

func (a *AppStackTemplate) BeforeCreate(tx *gorm.DB) error {
	if a.ID == "" {
		a.ID = domains.NewAppStackTemplateID()
	}
	if a.CreatedByID == "" {
		a.CreatedByID = createdByIDFromContext(tx.Statement.Context)
	}
	if a.OrgID == "" {
		a.OrgID = orgIDFromContext(tx.Statement.Context)
	}
	return nil
}

func (a *AppStackTemplate) AfterQuery(tx *gorm.DB) error {
	if a.Status.Status != "" {
		a.StatusValue = a.Status.Status
		a.StatusDescription = a.Status.StatusHumanDescription
	}
	return nil
}

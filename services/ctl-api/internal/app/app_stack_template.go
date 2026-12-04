package app

import (
	"time"

	"gorm.io/gorm"
	"gorm.io/plugin/soft_delete"

	"github.com/nuonco/nuon/pkg/shortid/domains"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/plugins/indexes"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/plugins/migrations"
)

type AppStackTemplateParameterSource string

const (
	AppStackTemplateParameterSourceInstall     AppStackTemplateParameterSource = "install"
	AppStackTemplateParameterSourceRunner      AppStackTemplateParameterSource = "runner"
	AppStackTemplateParameterSourcePhoneHome   AppStackTemplateParameterSource = "phone_home"
	AppStackTemplateParameterSourceConfig      AppStackTemplateParameterSource = "config"
	AppStackTemplateParameterSourceNestedStack AppStackTemplateParameterSource = "nested_stack"
)

const AppStackTemplateStatusSkipped Status = "skipped"

type AppStackTemplateParameter struct {
	Name   string                          `json:"name" temporaljson:"name,omitempty"`
	Type   string                          `json:"type" temporaljson:"type,omitempty"`
	Secret bool                            `json:"secret" temporaljson:"secret,omitempty"`
	Source AppStackTemplateParameterSource `json:"source" temporaljson:"source,omitempty"`

	Default    string `json:"default,omitempty" temporaljson:"default,omitempty"`
	HasDefault bool   `json:"has_default,omitempty" temporaljson:"has_default,omitempty"`

	NestedStack     string `json:"nested_stack,omitempty" temporaljson:"nested_stack,omitempty"`
	NestedParameter string `json:"nested_parameter,omitempty" temporaljson:"nested_parameter,omitempty"`
}

// Exactly one of Contents (with Checksum, StorageBucketKey, TemplateURL) or SkipReason is set once Status is
// success or skipped: a successful render has no skip reason, and a skipped row has no template bytes.
type AppStackTemplate struct {
	ID          string                `gorm:"primary_key;check:id_checker,char_length(id)=26" json:"id,omitzero" temporaljson:"id,omitzero,omitempty"`
	CreatedByID string                `json:"created_by_id,omitzero" gorm:"not null;default:null" temporaljson:"created_by_id,omitzero,omitempty"`
	CreatedBy   Account               `json:"created_by,omitzero" temporaljson:"created_by,omitzero,omitempty"`
	CreatedAt   time.Time             `json:"created_at,omitzero" gorm:"notnull" temporaljson:"created_at,omitzero,omitempty"`
	UpdatedAt   time.Time             `json:"updated_at,omitzero" gorm:"notnull" temporaljson:"updated_at,omitzero,omitempty"`
	DeletedAt   soft_delete.DeletedAt `gorm:"index" json:"-" temporaljson:"deleted_at,omitzero,omitempty"`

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

	StatusValue       Status `json:"status,omitzero" gorm:"-" swaggertype:"string" temporaljson:"-"`
	StatusDescription string `json:"status_description,omitzero" gorm:"-" temporaljson:"-"`

	SkipReason string `json:"skip_reason,omitempty" temporaljson:"skip_reason,omitzero,omitempty"`

	Contents []byte `json:"-" gorm:"type:jsonb" temporaljson:"contents,omitzero,omitempty"`
	Checksum string `json:"checksum,omitempty" temporaljson:"checksum,omitzero,omitempty"`

	StorageBucketKey string `json:"-" temporaljson:"storage_bucket_key,omitzero,omitempty"`

	TemplateURL string `json:"template_url,omitempty" temporaljson:"template_url,omitzero,omitempty"`

	TerraformContents []byte `json:"-" gorm:"type:jsonb" temporaljson:"terraform_contents,omitzero,omitempty"`
	TerraformChecksum string `json:"terraform_checksum,omitzero" temporaljson:"terraform_checksum,omitzero,omitempty"`

	Parameters []AppStackTemplateParameter `json:"parameters" gorm:"type:jsonb;serializer:json" swaggertype:"array,object" temporaljson:"parameters,omitzero,omitempty"`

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

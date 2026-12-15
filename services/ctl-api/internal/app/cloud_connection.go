package app

import (
	"time"

	"gorm.io/gorm"
	"gorm.io/plugin/soft_delete"

	"github.com/nuonco/nuon/pkg/shortid/domains"
)

type CloudConnectionStatus string

const (
	CloudConnectionStatusPending  CloudConnectionStatus = "pending"
	CloudConnectionStatusVerified CloudConnectionStatus = "verified"
	CloudConnectionStatusError    CloudConnectionStatus = "error"
)

type CloudConnectionPreset string

const (
	CloudConnectionPresetStacks CloudConnectionPreset = "stacks"
	CloudConnectionPresetECR    CloudConnectionPreset = "ecr"
	CloudConnectionPresetGAR    CloudConnectionPreset = "gar"
	CloudConnectionPresetACR    CloudConnectionPreset = "acr"
	CloudConnectionPresetCustom CloudConnectionPreset = "custom"
	// CloudConnectionPresetAWSMarketplaceSeller connects the AWS account that owns a
	// vendor's AWS Marketplace listings.
	CloudConnectionPresetAWSMarketplaceSeller CloudConnectionPreset = "aws-marketplace-seller"
)

type CloudConnection struct {
	ID                       string                `gorm:"primary_key;check:id_checker,char_length(id)=26" json:"id" temporaljson:"id,omitempty"`
	CreatedByID              string                `gorm:"not null;default:null" json:"created_by_id" temporaljson:"created_by_id,omitempty"`
	CreatedBy                Account               `json:"-" temporaljson:"created_by,omitempty"`
	CreatedAt                time.Time             `gorm:"notnull" json:"created_at" temporaljson:"created_at,omitempty"`
	UpdatedAt                time.Time             `gorm:"notnull" json:"updated_at" temporaljson:"updated_at,omitempty"`
	DeletedAt                soft_delete.DeletedAt `gorm:"index:idx_cloud_connections_org_platform_principal,priority:4" json:"-" temporaljson:"deleted_at,omitempty"`
	OrgID                    string                `gorm:"notnull;index:idx_cloud_connections_org_platform_principal,priority:1" json:"org_id" temporaljson:"org_id,omitempty"`
	Org                      Org                   `json:"-" temporaljson:"org,omitempty"`
	Name                     string                `gorm:"notnull" json:"name" temporaljson:"name,omitempty"`
	Platform                 CloudPlatform         `gorm:"notnull;index:idx_cloud_connections_org_platform_principal,priority:2" json:"platform" temporaljson:"platform,omitempty" swaggertype:"string" enums:"aws,gcp,azure"`
	TargetID                 string                `gorm:"notnull" json:"target_id" temporaljson:"target_id,omitempty"`
	Principal                string                `gorm:"notnull;index:idx_cloud_connections_org_platform_principal,priority:3" json:"principal" temporaljson:"principal,omitempty"`
	DefaultRegion            string                `gorm:"notnull;default:''" json:"default_region,omitempty" temporaljson:"default_region,omitempty"`
	Status                   CloudConnectionStatus `gorm:"notnull;default:'pending'" json:"status" temporaljson:"status,omitempty"`
	StatusMessage            string                `gorm:"notnull;default:''" json:"status_message,omitempty" temporaljson:"status_message,omitempty"`
	LastVerifiedAt           *time.Time            `json:"last_verified_at,omitempty" temporaljson:"last_verified_at,omitempty"`
	VerificationRequestedAt  *time.Time            `json:"verification_requested_at,omitempty" temporaljson:"verification_requested_at,omitempty"`
	Preset                   CloudConnectionPreset `gorm:"notnull;default:'stacks'" json:"preset" temporaljson:"preset,omitempty"`
	GCPProjectNumber         string                `gorm:"column:gcp_project_number;notnull;default:''" json:"gcp_project_number,omitempty" temporaljson:"gcp_project_number,omitempty"`
	AzureTenantID            string                `gorm:"column:azure_tenant_id;notnull;default:''" json:"azure_tenant_id,omitempty" temporaljson:"azure_tenant_id,omitempty"`
	AzureRegistryID          string                `gorm:"column:azure_registry_id;notnull;default:''" json:"azure_registry_id,omitempty" temporaljson:"azure_registry_id,omitempty"`
	AzureRegistryLoginServer string                `gorm:"column:azure_registry_login_server;notnull;default:''" json:"azure_registry_login_server,omitempty" temporaljson:"azure_registry_login_server,omitempty"`
	Queues                   []Queue               `json:"queues,omitzero" gorm:"polymorphic:Owner;polymorphicValue:cloud_connections" temporaljson:"queues,omitzero,omitempty"`
}

func (c *CloudConnection) BeforeCreate(tx *gorm.DB) error {
	if c.ID == "" {
		c.ID = domains.NewCloudConnectionID()
	}
	if c.Status == "" {
		c.Status = CloudConnectionStatusPending
	}
	if c.OrgID == "" {
		c.OrgID = orgIDFromContext(tx.Statement.Context)
	}
	if c.CreatedByID == "" {
		c.CreatedByID = createdByIDFromContext(tx.Statement.Context)
	}
	return nil
}

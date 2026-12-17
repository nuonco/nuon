package app

import (
	"regexp"
	"strings"
	"time"

	"github.com/lib/pq"
	"gorm.io/gorm"
	"gorm.io/plugin/soft_delete"

	"github.com/nuonco/nuon/pkg/config"
	"github.com/nuonco/nuon/pkg/generics"
	"github.com/nuonco/nuon/pkg/shortid/domains"
	"github.com/nuonco/nuon/pkg/types/state"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/plugins/indexes"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/plugins/migrations"
)

const (
	AWSMarketplaceECRDomain        = "709825985650.dkr.ecr.us-east-1.amazonaws.com"
	AWSMarketplaceECRRegion        = "us-east-1"
	InstallLabelAWSMarketplace     = "aws-marketplace"
	InstallLabelAgreementID        = "aws-marketplace-agreement-id"
	InstallLabelBuyerAccountID     = "aws-marketplace-account-id"
	InstallLabelAgreementStatus    = "marketplace-agreement"
	InstallLabelLegacyAgreementKey = "aws_marketplace_agreement_id"
	InstallLabelPreSuspendApproval = "marketplace-pre-suspend-approval"
)

var nonOCIRepoLeafChars = regexp.MustCompile(`[^a-z0-9._-]+`)

type AppAWSMarketplaceConfig struct {
	ID          string                `gorm:"primarykey;check:id_checker,char_length(id)=26" json:"id,omitzero" temporaljson:"id,omitzero,omitempty"`
	CreatedByID string                `json:"created_by_id,omitzero" gorm:"not null;default:null" temporaljson:"created_by_id,omitzero,omitempty"`
	CreatedBy   Account               `json:"-" temporaljson:"created_by,omitzero,omitempty"`
	CreatedAt   time.Time             `json:"created_at,omitzero" temporaljson:"created_at,omitzero,omitempty"`
	UpdatedAt   time.Time             `json:"updated_at,omitzero" temporaljson:"updated_at,omitzero,omitempty"`
	DeletedAt   soft_delete.DeletedAt `json:"-" temporaljson:"deleted_at,omitzero,omitempty"`

	OrgID string `json:"org_id,omitzero" gorm:"notnull;default null" temporaljson:"org_id,omitzero,omitempty"`
	Org   Org    `faker:"-" json:"-" temporaljson:"org,omitzero,omitempty"`

	AppID       string `json:"app_id,omitzero" temporaljson:"app_id,omitzero,omitempty"`
	AppConfigID string `json:"app_config_id,omitzero" temporaljson:"app_config_id,omitzero,omitempty"`

	SaaSProductID           string         `json:"saas_product_id,omitempty" gorm:"column:saas_product_id;default null" temporaljson:"saas_product_id,omitempty"`
	ContainerProductID      string         `json:"container_product_id,omitempty" gorm:"default null" temporaljson:"container_product_id,omitempty"`
	DeliveryOptionID        string         `json:"delivery_option_id,omitempty" gorm:"default null" temporaljson:"delivery_option_id,omitempty"`
	SellerCloudConnectionID string         `json:"seller_cloud_connection_id,omitempty" gorm:"default null" temporaljson:"seller_cloud_connection_id,omitempty"`
	RepositoryPrefix        string         `json:"repository_prefix,omitempty" gorm:"default null" temporaljson:"repository_prefix,omitempty"`
	PackageBucketName       string         `json:"package_bucket_name,omitempty" gorm:"default null" temporaljson:"package_bucket_name,omitempty"`
	PackageBucketRegion     string         `json:"package_bucket_region,omitempty" gorm:"default null" temporaljson:"package_bucket_region,omitempty"`
	DirectECRPull           bool           `json:"direct_ecr_pull" gorm:"default false" temporaljson:"direct_ecr_pull,omitempty"`
	AutoPublishTemplates    bool           `json:"auto_publish_templates" gorm:"default false" temporaljson:"auto_publish_templates,omitempty"`
	BuyerInputs             pq.StringArray `json:"buyer_inputs,omitempty" gorm:"type:text[]" swaggertype:"array,string" temporaljson:"buyer_inputs,omitempty"`
	GracePeriod             string         `json:"grace_period,omitempty" gorm:"default null" temporaljson:"grace_period,omitempty"`
	ListingBranch           string         `json:"listing_branch,omitempty" gorm:"default null" temporaljson:"listing_branch,omitempty"`
	LaunchInputs            pq.StringArray `json:"launch_inputs,omitempty" gorm:"type:text[]" swaggertype:"array,string" temporaljson:"launch_inputs,omitempty"`
	ResourceTagDomain       string         `json:"resource_tag_domain,omitempty" gorm:"default null" temporaljson:"resource_tag_domain,omitempty"`
	FulfillmentURL          string         `json:"fulfillment_url,omitempty" gorm:"default null" temporaljson:"fulfillment_url,omitempty"`
	LaunchURL               string         `json:"launch_url,omitempty" gorm:"default null" temporaljson:"launch_url,omitempty"`

	StackInputDefaults map[string]string                       `json:"stack_input_defaults,omitempty" gorm:"type:jsonb;serializer:json" temporaljson:"stack_input_defaults,omitempty"`
	WorkloadBoundaries []config.AWSMarketplaceWorkloadBoundary `json:"workload_boundaries,omitempty" gorm:"type:jsonb;serializer:json" temporaljson:"workload_boundaries,omitempty"`

	Listing *config.AWSMarketplaceListingConfig `json:"listing,omitempty" gorm:"type:jsonb;serializer:json" temporaljson:"listing,omitempty"`
}

// AWSMarketplaceAgreementCheckEmitter is the hourly install cron that rechecks the
// buyer's agreement with AWS.
const AWSMarketplaceAgreementCheckEmitter = "aws-marketplace-agreement-check"

// ControlPlaneInstallCronEmitters only call AWS from the control plane, so they keep
// running while the install's runner is offline or disabled.
var ControlPlaneInstallCronEmitters = []string{AWSMarketplaceAgreementCheckEmitter}

// DefaultAWSMarketplaceGracePeriod is how long an install keeps running after its
// agreement ends when the app sets no grace_period. AWS can still reinstate the
// same agreement in that window; subscribing again creates a new agreement and a
// new install.
const DefaultAWSMarketplaceGracePeriod = 7 * 24 * time.Hour

func (a *AppAWSMarketplaceConfig) GracePeriodDuration() time.Duration {
	if a == nil || a.GracePeriod == "" {
		return DefaultAWSMarketplaceGracePeriod
	}
	d, err := time.ParseDuration(a.GracePeriod)
	if err != nil || d < time.Minute {
		return DefaultAWSMarketplaceGracePeriod
	}
	return d
}

// ResourceTagDomainOrDefault returns resource_tag_domain, or nuon.co when unset.
func (a *AppAWSMarketplaceConfig) ResourceTagDomainOrDefault() string {
	if a == nil || a.ResourceTagDomain == "" {
		return config.DefaultAWSMarketplaceResourceTagDomain
	}
	return a.ResourceTagDomain
}

// InstallTagKey is install.<resource_tag_domain>/id on buyer AWS resources.
func (a *AppAWSMarketplaceConfig) InstallTagKey() string {
	return "install." + a.ResourceTagDomainOrDefault() + "/id"
}

func (a *AppAWSMarketplaceConfig) Indexes(db *gorm.DB) []migrations.Index {
	return []migrations.Index{
		{
			Name:    indexes.Name(db, &AppAWSMarketplaceConfig{}, "org_id"),
			Columns: []string{"org_id"},
		},
		{
			Name:    indexes.Name(db, &AppAWSMarketplaceConfig{}, "app_config_id"),
			Columns: []string{"app_config_id"},
		},
		{
			Name:    indexes.Name(db, &AppAWSMarketplaceConfig{}, "saas_product_id"),
			Columns: []string{"saas_product_id"},
		},
		{
			Name:    indexes.Name(db, &AppAWSMarketplaceConfig{}, "app_id_created_at"),
			Columns: []string{"app_id", "created_at DESC"},
		},
	}
}

func (a *AppAWSMarketplaceConfig) BeforeCreate(tx *gorm.DB) error {
	if a.ID == "" {
		a.ID = domains.NewAppCfgID()
	}
	if a.CreatedByID == "" {
		a.CreatedByID = createdByIDFromContext(tx.Statement.Context)
	}
	if a.OrgID == "" {
		a.OrgID = orgIDFromContext(tx.Statement.Context)
	}
	return nil
}

const AWSMarketplaceStackUpdateHint = "its stack runs the listing's Quick Launch template, so publish stack changes with `nuon marketplace stage --submit` and update the stack in CloudFormation"

func IsAWSMarketplaceInstall(install *Install) bool {
	if install == nil || install.Labels == nil {
		return false
	}
	if strings.EqualFold(install.Labels[InstallLabelAWSMarketplace], "true") {
		return true
	}
	if install.Labels[InstallLabelAgreementID] != "" || install.Labels[InstallLabelLegacyAgreementKey] != "" {
		return true
	}
	return false
}

func SanitizeMarketplaceRepoLeaf(componentName string) string {
	s := strings.ToLower(strings.TrimSpace(componentName))
	s = nonOCIRepoLeafChars.ReplaceAllString(s, "-")
	s = strings.Trim(s, "._-")
	if s == "" {
		return "component"
	}
	return s
}

func ResolveMarketplaceOCIOutputs(mpCfg *AppAWSMarketplaceConfig, install *Install, build *ComponentBuild, componentName string) (state.OCIArtifactOutputs, bool) {
	if build == nil || !IsAWSMarketplaceInstall(install) {
		return state.OCIArtifactOutputs{}, false
	}
	digest := generics.FirstNonEmptyString(build.MarketplaceDigest, build.SourceDigest)
	if !strings.HasPrefix(digest, "sha256:") {
		return state.OCIArtifactOutputs{}, false
	}

	repo := strings.TrimSpace(build.MarketplaceRepository)
	if repo == "" && mpCfg != nil && mpCfg.DirectECRPull && strings.TrimSpace(mpCfg.RepositoryPrefix) != "" {
		leaf := componentName
		if leaf == "" {
			leaf = build.ComponentName
		}
		if leaf == "" {
			leaf = build.ComponentConfigConnection.Component.Name
		}
		repo = AWSMarketplaceECRDomain + "/" + strings.Trim(mpCfg.RepositoryPrefix, "/") + "/" + SanitizeMarketplaceRepoLeaf(leaf)
	}
	if repo == "" {
		return state.OCIArtifactOutputs{}, false
	}

	displayTag := generics.FirstNonEmptyString(build.ResolvedTag, "latest")
	tagWithDigest := displayTag + "@" + digest
	ref := repo + "@" + digest
	mediaType := generics.FirstNonEmptyString(build.SourceMediaType, "application/vnd.oci.image.manifest.v1+json")

	return state.OCIArtifactOutputs{
		Repository: repo,
		Tag:        tagWithDigest,
		Ref:        ref,
		DisplayTag: displayTag,
		Digest:     digest,
		MediaType:  mediaType,
		URLs:       []string{ref},
	}, true
}

package config

import (
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/invopop/jsonschema"
)

var (
	awsMarketplaceRepoPrefixPattern        = regexp.MustCompile(`^[a-z0-9]+(?:[._/-][a-z0-9]+)*$`)
	awsMarketplaceResourceTagDomainPattern = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+$`)
)

// DefaultAWSMarketplaceResourceTagDomain is the tag domain on buyer AWS resources when
// resource_tag_domain is unset.
const DefaultAWSMarketplaceResourceTagDomain = "nuon.co"

type AWSMarketplaceConfig struct {
	SaaSProductID           string                       `mapstructure:"saas_product_id,omitempty" toml:"saas_product_id,omitempty" json:"saas_product_id,omitempty"`
	ContainerProductID      string                       `mapstructure:"container_product_id,omitempty" toml:"container_product_id,omitempty" json:"container_product_id,omitempty"`
	DeliveryOptionID        string                       `mapstructure:"delivery_option_id,omitempty" toml:"delivery_option_id,omitempty" json:"delivery_option_id,omitempty"`
	SellerCloudConnectionID string                       `mapstructure:"seller_cloud_connection_id,omitempty" toml:"seller_cloud_connection_id,omitempty" json:"seller_cloud_connection_id,omitempty"`
	RepositoryPrefix        string                       `mapstructure:"repository_prefix,omitempty" toml:"repository_prefix,omitempty" json:"repository_prefix,omitempty"`
	PackageBucketName       string                       `mapstructure:"package_bucket_name,omitempty" toml:"package_bucket_name,omitempty" json:"package_bucket_name,omitempty"`
	PackageBucketRegion     string                       `mapstructure:"package_bucket_region,omitempty" toml:"package_bucket_region,omitempty" json:"package_bucket_region,omitempty"`
	DirectECRPull           bool                         `mapstructure:"direct_ecr_pull,omitempty" toml:"direct_ecr_pull,omitempty" json:"direct_ecr_pull,omitempty"`
	AutoPublishTemplates    bool                         `mapstructure:"auto_publish_templates,omitempty" toml:"auto_publish_templates,omitempty" json:"auto_publish_templates,omitempty"`
	BuyerInputs             []string                     `mapstructure:"buyer_inputs,omitempty" toml:"buyer_inputs,omitempty" json:"buyer_inputs,omitempty"`
	GracePeriod             string                       `mapstructure:"grace_period,omitempty" toml:"grace_period,omitempty" json:"grace_period,omitempty"`
	ListingBranch           string                       `mapstructure:"listing_branch,omitempty" toml:"listing_branch,omitempty" json:"listing_branch,omitempty"`
	ResourceTagDomain       string                       `mapstructure:"resource_tag_domain,omitempty" toml:"resource_tag_domain,omitempty" json:"resource_tag_domain,omitempty"`
	Listing                 *AWSMarketplaceListingConfig `mapstructure:"listing,omitempty" toml:"listing,omitempty" json:"listing,omitempty"`
}

func (a AWSMarketplaceConfig) JSONSchemaExtend(schema *jsonschema.Schema) {
	NewSchemaBuilder(schema).
		Field("saas_product_id").Short("AWS Marketplace SaaS product ID").
		Long("Entity ID of the AWS Marketplace SaaS product backing Quick Launch subscriptions.").
		Example("prod-0123456789abcdef0").
		Field("container_product_id").Short("AWS Marketplace container add-on product ID").
		Long("Entity ID of the AWS Marketplace container product hosting runner and component images.").
		Example("prod-abcdef0123456789a").
		Field("delivery_option_id").Short("Quick Launch delivery option ID").
		Long("Delivery option ID of the SaaS Quick Launch CloudFormation template.").
		Example("do-0123456789abcdef0").
		Field("seller_cloud_connection_id").Short("seller AWS cloud connection ID").
		Long("CloudConnection ID used to assume the seller IAM role in the vendor's AWS Marketplace account.").
		Field("repository_prefix").Short("Marketplace ECR repository prefix").
		Long("Repository prefix under 709825985650.dkr.ecr.us-east-1.amazonaws.com where images are published.").
		Example("acme/enterprise").
		Field("package_bucket_name").Short("Quick Launch S3 package bucket").
		Long("S3 bucket in the seller account where compiled Quick Launch template packages are uploaded.").
		Field("package_bucket_region").Short("Quick Launch S3 package bucket region").
		Long("AWS region of package_bucket_name.").
		Example("us-east-1").
		Field("direct_ecr_pull").Short("pull images directly from Marketplace ECR").
		Long("When true, Marketplace installs skip copying images into a buyer ECR repository and reference 709825985650.dkr.ecr.us-east-1.amazonaws.com digests directly.").
		Example(true).
		Field("auto_publish_templates").Short("submit template changes after each sync").
		Long("When true, every sync that makes this the app's current config stages the Quick Launch package and, when the compiled template differs from the one last submitted, starts the AWS Marketplace change set, as nuon marketplace stage --submit does. A sync while a template change set is running waits for it to finish. Needs saas_product_id or a created listing, seller_cloud_connection_id, and package_bucket_name. AWS Marketplace still scans and reviews each change set before buyers see it; a failure shows on the app's AWS Marketplace page.").
		Example(false).
		Field("buyer_inputs").Short("install inputs collected during Marketplace fulfillment").
		Long("Names of app inputs collected during Step 2 Marketplace fulfillment.").
		Field("listing").Short("AWS Marketplace listing").
		Long("Listing content and pricing that nuon marketplace listing reconciles on the seller's product.").
		Field("grace_period").Short("time before an ended subscription is deprovisioned").
		Long("How long an install keeps running after its AWS Marketplace agreement ends, as a duration such as 168h. The install is suspended right away and deprovisioned when the grace period is over; a buyer who subscribes again gets a new install. Defaults to 168h (7 days); the minimum is 1m.").
		Example("168h").
		Field("listing_branch").Short("app branch that drives the listing").
		Long("Name of the app branch whose aws_marketplace config drives the live listing, for apps with more than one branch that syncs this block. Set it to the listing branch's own name in that branch's config; other branches can leave it unset or set it too, and never take over the listing. Without a branch that names itself, the newest synced config drives the listing, except a config that names a different branch than its own.").
		Example("main").
		Field("resource_tag_domain").Short("domain used in buyer AWS resource tags").
		Long("DNS domain used to build install, org, app, and runner tags on buyer-account AWS resources (install.<domain>/id, org.<domain>/id, app.<domain>/id, runner.<domain>/id, runner.<domain>/assumable). Defaults to nuon.co. When set to any other domain, Nuon skips legacy nuon_install_id and uses <domain> for those tags; network.nuon.co/domain stays on the runner security group so sandboxes can find it.").
		Example("example.com")
}

func (a *AWSMarketplaceConfig) Validate() error {
	if a == nil {
		return nil
	}
	if a.RepositoryPrefix != "" && !awsMarketplaceRepoPrefixPattern.MatchString(a.RepositoryPrefix) {
		return ErrConfig{
			Description: fmt.Sprintf("aws_marketplace repository_prefix %q is invalid, must be a lowercase OCI repository path", a.RepositoryPrefix),
		}
	}
	if a.GracePeriod != "" {
		d, err := time.ParseDuration(a.GracePeriod)
		if err != nil || d < time.Minute {
			return ErrConfig{
				Description: fmt.Sprintf("aws_marketplace grace_period %q is invalid, must be a duration of at least 1m, such as 168h", a.GracePeriod),
			}
		}
	}
	if a.ListingBranch != "" && strings.TrimSpace(a.ListingBranch) != a.ListingBranch {
		return ErrConfig{
			Description: fmt.Sprintf("aws_marketplace listing_branch %q is invalid, must be an app branch name without leading or trailing whitespace", a.ListingBranch),
		}
	}
	if a.ResourceTagDomain != "" {
		domain := strings.ToLower(strings.TrimSpace(a.ResourceTagDomain))
		if domain != a.ResourceTagDomain || !awsMarketplaceResourceTagDomainPattern.MatchString(domain) {
			return ErrConfig{
				Description: fmt.Sprintf("aws_marketplace resource_tag_domain %q is invalid, must be a lowercase DNS domain such as example.com", a.ResourceTagDomain),
			}
		}
	}
	return a.Listing.Validate()
}

// ResourceTagDomainOrDefault returns resource_tag_domain, or nuon.co when unset.
func (a *AWSMarketplaceConfig) ResourceTagDomainOrDefault() string {
	if a == nil || a.ResourceTagDomain == "" {
		return DefaultAWSMarketplaceResourceTagDomain
	}
	return a.ResourceTagDomain
}

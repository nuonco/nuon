package config

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"github.com/invopop/jsonschema"
)

const (
	AWSMarketplaceListingVisibilityLimited = "limited"
	AWSMarketplaceListingVisibilityPublic  = "public"

	AWSMarketplaceListingPricingContract = "contract"
)

var (
	awsMarketplaceAccountIDPattern   = regexp.MustCompile(`^[0-9]{12}$`)
	awsMarketplaceDimensionKeyRegexp = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,62}$`)
)

type AWSMarketplaceListingConfig struct {
	Title            string                       `mapstructure:"title" toml:"title" json:"title"`
	ShortDescription string                       `mapstructure:"short_description" toml:"short_description" json:"short_description"`
	LongDescription  string                       `mapstructure:"long_description" toml:"long_description" json:"long_description"`
	LogoURL          string                       `mapstructure:"logo_url,omitempty" toml:"logo_url,omitempty" json:"logo_url,omitempty"`
	Highlights       []string                     `mapstructure:"highlights,omitempty" toml:"highlights,omitempty" json:"highlights,omitempty"`
	Categories       []string                     `mapstructure:"categories" toml:"categories" json:"categories"`
	Support          string                       `mapstructure:"support,omitempty" toml:"support,omitempty" json:"support,omitempty"`
	EULA             string                       `mapstructure:"eula,omitempty" toml:"eula,omitempty" json:"eula,omitempty"`
	Visibility       string                       `mapstructure:"visibility,omitempty" toml:"visibility,omitempty" json:"visibility,omitempty"`
	Allowlist        []string                     `mapstructure:"allowlist,omitempty" toml:"allowlist,omitempty" json:"allowlist,omitempty"`
	Pricing          AWSMarketplaceListingPricing `mapstructure:"pricing" toml:"pricing" json:"pricing"`
}

type AWSMarketplaceListingPricing struct {
	Model      string                                  `mapstructure:"model" toml:"model" json:"model"`
	Dimensions []AWSMarketplaceListingPricingDimension `mapstructure:"dimension" toml:"dimension" json:"dimension"`
}

type AWSMarketplaceListingPricingDimension struct {
	Key          string `mapstructure:"key" toml:"key" json:"key"`
	Name         string `mapstructure:"name" toml:"name" json:"name"`
	Unit         string `mapstructure:"unit" toml:"unit" json:"unit"`
	Price12Month int    `mapstructure:"price_12_months" toml:"price_12_months" json:"price_12_months"`
}

func (l AWSMarketplaceListingConfig) JSONSchemaExtend(schema *jsonschema.Schema) {
	NewSchemaBuilder(schema).
		Field("title").Short("listing title").
		Long("Product name buyers see on AWS Marketplace.").
		Example("Acme Enterprise").
		Field("short_description").Short("listing summary").
		Long("One-line summary shown in search results.").
		Field("long_description").Short("listing description").
		Long("Full description shown on the product page.").
		Field("logo_url").Short("listing logo URL").
		Long("Required. HTTPS URL of the product logo in a publicly readable Amazon S3 object, which AWS Marketplace requires.").
		Example("https://acme-assets.s3.amazonaws.com/logo.png").
		Field("highlights").Short("listing highlights").
		Long("Required. One to three short bullets shown on the product page.").
		Field("categories").Short("listing categories").
		Long("One to three AWS Marketplace categories, such as Infrastructure Software.").
		Example([]string{"Infrastructure Software"}).
		Field("support").Short("support description").
		Long("How buyers reach support.").
		Field("eula").Short("end user license agreement").
		Long("standard for the AWS standard contract, or an HTTPS URL to a custom EULA.").
		Example("standard").
		Field("visibility").Short("listing visibility").
		Long("limited shows the listing only to accounts in allowlist. public is a separate change that AWS reviews, and is applied with nuon marketplace listing publish.").
		Example("limited").
		Field("allowlist").Short("buyer accounts allowed while limited").
		Long("12-digit AWS account IDs that can see and subscribe to a limited listing. A limited listing needs at least one.").
		Field("pricing").Short("listing pricing").
		Long("Pricing model for the listing. Only contract is supported, with a price of zero.")
}

func (p AWSMarketplaceListingPricing) JSONSchemaExtend(schema *jsonschema.Schema) {
	NewSchemaBuilder(schema).
		Field("model").Short("pricing model").
		Example("contract").
		Field("dimension").Short("pricing dimensions").
		Long("Units buyers are charged for. Each dimension is priced at zero for now.")
}

func (d AWSMarketplaceListingPricingDimension) JSONSchemaExtend(schema *jsonschema.Schema) {
	NewSchemaBuilder(schema).
		Field("key").Short("dimension key").
		Long("Stable identifier for the dimension, lowercase letters, digits, hyphens or underscores.").
		Example("enterprise").
		Field("name").Short("dimension name").
		Field("unit").Short("dimension unit").
		Example("Units").
		Field("price_12_months").Short("12-month price").
		Long("Must be zero in this release.").
		Example(0)
}

func (l *AWSMarketplaceListingConfig) Validate() error {
	if l == nil {
		return nil
	}
	if strings.TrimSpace(l.Title) == "" {
		return awsMarketplaceListingErr("title is required")
	}
	if strings.TrimSpace(l.ShortDescription) == "" {
		return awsMarketplaceListingErr("short_description is required")
	}
	if strings.TrimSpace(l.LongDescription) == "" {
		return awsMarketplaceListingErr("long_description is required")
	}
	if err := requireS3URL(l.LogoURL); err != nil {
		return awsMarketplaceListingErr(fmt.Sprintf("logo_url %s", err))
	}
	if len(l.Highlights) == 0 || len(l.Highlights) > 3 {
		return awsMarketplaceListingErr("highlights needs one to three entries")
	}
	if len(l.Categories) == 0 || len(l.Categories) > 3 {
		return awsMarketplaceListingErr("categories needs one to three entries")
	}
	if l.EULA != "" && l.EULA != "standard" && requireHTTPSURL(l.EULA) != nil {
		return awsMarketplaceListingErr("eula must be standard or an HTTPS URL")
	}
	switch l.Visibility {
	case "", AWSMarketplaceListingVisibilityLimited, AWSMarketplaceListingVisibilityPublic:
	default:
		return awsMarketplaceListingErr(fmt.Sprintf("visibility %q must be limited or public", l.Visibility))
	}
	for _, account := range l.Allowlist {
		if !awsMarketplaceAccountIDPattern.MatchString(account) {
			return awsMarketplaceListingErr(fmt.Sprintf("allowlist entry %q must be a 12-digit AWS account ID", account))
		}
	}
	// AWS cannot clear a product's buyer targeting, so an emptied allowlist
	// would leave every account that was on it able to subscribe.
	if l.Visibility != AWSMarketplaceListingVisibilityPublic && len(l.Allowlist) == 0 {
		return awsMarketplaceListingErr("allowlist needs at least one account while visibility is limited")
	}
	return l.Pricing.validate()
}

func (p AWSMarketplaceListingPricing) validate() error {
	if p.Model != AWSMarketplaceListingPricingContract {
		return awsMarketplaceListingErr(fmt.Sprintf("pricing model %q is not supported, use contract", p.Model))
	}
	if len(p.Dimensions) == 0 {
		return awsMarketplaceListingErr("pricing needs at least one dimension")
	}
	seen := make(map[string]bool, len(p.Dimensions))
	for _, d := range p.Dimensions {
		if !awsMarketplaceDimensionKeyRegexp.MatchString(d.Key) {
			return awsMarketplaceListingErr(fmt.Sprintf("dimension key %q must be lowercase letters, digits, hyphens or underscores", d.Key))
		}
		if seen[d.Key] {
			return awsMarketplaceListingErr(fmt.Sprintf("dimension key %q is used more than once", d.Key))
		}
		seen[d.Key] = true
		if strings.TrimSpace(d.Name) == "" || strings.TrimSpace(d.Unit) == "" {
			return awsMarketplaceListingErr(fmt.Sprintf("dimension %q needs a name and a unit", d.Key))
		}
		if d.Price12Month != 0 {
			return awsMarketplaceListingErr(fmt.Sprintf("dimension %q price_12_months must be 0, paid pricing is not supported yet", d.Key))
		}
	}
	return nil
}

var awsMarketplaceS3HostPattern = regexp.MustCompile(`^([a-z0-9.-]+\.)?s3([.-][a-z0-9-]+)*\.amazonaws\.com$`)

// requireS3URL checks for the publicly readable S3 object AWS Marketplace
// requires for a listing logo.
func requireS3URL(raw string) error {
	if err := requireHTTPSURL(raw); err != nil {
		return err
	}
	u, _ := url.Parse(raw)
	if !awsMarketplaceS3HostPattern.MatchString(strings.ToLower(u.Hostname())) {
		return fmt.Errorf("must be an Amazon S3 URL")
	}
	return nil
}

func requireHTTPSURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return fmt.Errorf("must be an HTTPS URL")
	}
	return nil
}

func awsMarketplaceListingErr(description string) error {
	return ErrConfig{Description: "aws_marketplace listing " + description}
}

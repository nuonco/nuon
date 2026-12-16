package awsmarketplace

import (
	"encoding/json"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	catalogtypes "github.com/aws/aws-sdk-go-v2/service/marketplacecatalog/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nuonco/nuon/pkg/config"
)

var listingURLs = DeliveryURLs{
	FulfillmentURL: "https://api.acme.example.com/v1/aws-marketplace/fulfillment",
	LaunchURL:      "https://api.acme.example.com/v1/aws-marketplace/launch",
}

func listingFixture() *config.AWSMarketplaceListingConfig {
	return &config.AWSMarketplaceListingConfig{
		Title:            "Acme Enterprise",
		ShortDescription: "Acme in your AWS account.",
		LongDescription:  "Acme runs in the buyer's AWS account.",
		LogoURL:          "https://acme-assets.s3.amazonaws.com/logo.png",
		Highlights:       []string{"Runs in your account"},
		Categories:       []string{"Infrastructure Software"},
		Support:          "support@example.com",
		Allowlist:        []string{"222222222222", "111111111111"},
		Pricing: config.AWSMarketplaceListingPricing{
			Model:      "contract",
			Dimensions: []config.AWSMarketplaceListingPricingDimension{{Key: "installs", Name: "Installs", Unit: "Units"}},
		},
	}
}

func changeTypes(changes []Change) []string {
	out := make([]string, 0, len(changes))
	for _, c := range changes {
		out = append(out, c.ChangeType+"/"+c.EntityType)
	}
	return out
}

func decode(t *testing.T, v any, out any) {
	raw, err := json.Marshal(v)
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(raw, out))
}

func TestCreateListingChanges(t *testing.T) {
	templateURL := "https://acme-pkg.s3.us-east-1.amazonaws.com/pkg/abc/template.json"
	changes, err := CreateListingChanges(listingFixture(), DeploymentTemplate{Title: "Acme Enterprise 2026-12-16", TemplateURL: templateURL}, listingURLs)
	require.NoError(t, err)

	assert.Equal(t, []string{
		"CreateProduct/SaaSProduct@1.0",
		"UpdateInformation/SaaSProduct@1.0",
		"AddDeliveryOptions/SaaSProduct@1.0",
		"AddDimensions/SaaSProduct@1.0",
		"UpdateTargeting/SaaSProduct@1.0",
		"ReleaseProduct/SaaSProduct@1.0",
		"CreateOffer/Offer@1.0",
		"UpdatePricingTerms/Offer@1.0",
		"UpdateLegalTerms/Offer@1.0",
		"UpdateSupportTerms/Offer@1.0",
		"UpdateInformation/Offer@1.0",
		"UpdateRenewalTerms/Offer@1.0",
		"ReleaseOffer/Offer@1.0",
	}, changeTypes(changes))

	assert.Equal(t, CreateProductChangeName, changes[0].ChangeName)
	assert.Empty(t, changes[0].EntityID)
	assert.Equal(t, CreateOfferChangeName, changes[6].ChangeName)
	assert.Empty(t, changes[6].EntityID)
	for _, c := range changes[1:6] {
		assert.Equal(t, "$CreateProductChange.Entity.Identifier", c.EntityID, c.ChangeType)
	}
	for _, c := range changes[7:] {
		assert.Equal(t, "$CreateOfferChange.Entity.Identifier", c.EntityID, c.ChangeType)
	}
	assert.Equal(t, map[string]any{"ProductId": "$CreateProductChange.Entity.Identifier"}, changes[6].Details)

	var info map[string]any
	decode(t, changes[1].Details, &info)
	assert.Equal(t, "Acme Enterprise", info["ProductTitle"])
	assert.Equal(t, "https://acme-assets.s3.amazonaws.com/logo.png", info["LogoUrl"])
	assert.Equal(t, []any{"infrastructure software"}, info["SearchKeywords"])

	var delivery struct {
		DeliveryOptions []struct {
			Details struct {
				SaaS struct {
					FulfillmentURL      string `json:"FulfillmentUrl"`
					LaunchURL           string `json:"LaunchUrl"`
					QuickLaunchEnabled  bool
					DeploymentTemplates []struct {
						Title                 string
						IamPolicy             string
						CloudFormationDetails struct {
							TemplateURL      string `json:"TemplateUrl"`
							DefaultStackName string
						}
					}
				} `json:"SaaSUrlDeliveryOptionDetails"`
			}
		}
	}
	decode(t, changes[2].Details, &delivery)
	require.Len(t, delivery.DeliveryOptions, 1)
	saas := delivery.DeliveryOptions[0].Details.SaaS
	assert.True(t, saas.QuickLaunchEnabled)
	assert.Equal(t, listingURLs.FulfillmentURL, saas.FulfillmentURL)
	require.Len(t, saas.DeploymentTemplates, 1)
	assert.Equal(t, templateURL, saas.DeploymentTemplates[0].CloudFormationDetails.TemplateURL)
	assert.Equal(t, "Acme Enterprise 2026-12-16", saas.DeploymentTemplates[0].Title)
	assert.Equal(t, ListingStackName, saas.DeploymentTemplates[0].CloudFormationDetails.DefaultStackName)
	var policy struct {
		Version   string
		Statement []struct{ Resource any }
	}
	require.NoError(t, json.Unmarshal([]byte(saas.DeploymentTemplates[0].IamPolicy), &policy))
	assert.Equal(t, "2012-10-17", policy.Version)
	require.NotEmpty(t, policy.Statement)
	assert.Equal(t, "arn:aws:cloudformation:*:*:stack/*/*", policy.Statement[0].Resource)

	var targeting map[string]any
	decode(t, changes[4].Details, &targeting)
	assert.Equal(t, map[string]any{"BuyerAccounts": []any{"111111111111", "222222222222"}}, targeting["PositiveTargeting"])

	var pricing struct {
		PricingModel string
		Terms        []struct {
			Type      string
			RateCards []struct {
				Selector struct{ Type, Value string }
				RateCard []struct{ DimensionKey, Price string }
			}
		}
	}
	decode(t, changes[7].Details, &pricing)
	assert.Equal(t, "Free", pricing.PricingModel)
	require.Len(t, pricing.Terms, 1)
	assert.Equal(t, "ConfigurableUpfrontPricingTerm", pricing.Terms[0].Type)
	assert.Equal(t, "P12M", pricing.Terms[0].RateCards[0].Selector.Value)
	assert.Equal(t, []struct{ DimensionKey, Price string }{{"installs", "0.00"}}, pricing.Terms[0].RateCards[0].RateCard)

	var legal map[string]any
	decode(t, changes[8].Details, &legal)
	assert.Equal(t, []any{map[string]any{"Type": "LegalTerm", "Documents": []any{map[string]any{"Type": "StandardEula", "Version": "2022-07-14"}}}}, legal["Terms"])
}

func TestCreateListingChangesWithoutAllowlist(t *testing.T) {
	l := listingFixture()
	l.Visibility = config.AWSMarketplaceListingVisibilityPublic
	l.Allowlist = nil
	changes, err := CreateListingChanges(l, DeploymentTemplate{TemplateURL: "https://example.com/template.json"}, listingURLs)
	require.NoError(t, err)
	assert.NotContains(t, changeTypes(changes), "UpdateTargeting/SaaSProduct@1.0")
}

func TestCreateListingChangesRequirements(t *testing.T) {
	cases := map[string]struct {
		mutate      func(*config.AWSMarketplaceListingConfig)
		templateURL string
		urls        DeliveryURLs
		want        string
	}{
		"logo":       {mutate: func(l *config.AWSMarketplaceListingConfig) { l.LogoURL = "" }, templateURL: "t", urls: listingURLs, want: "logo_url"},
		"highlights": {mutate: func(l *config.AWSMarketplaceListingConfig) { l.Highlights = nil }, templateURL: "t", urls: listingURLs, want: "highlights"},
		"template":   {mutate: func(*config.AWSMarketplaceListingConfig) {}, urls: listingURLs, want: "template"},
		"urls":       {mutate: func(*config.AWSMarketplaceListingConfig) {}, templateURL: "t", want: "fulfillment"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			l := listingFixture()
			tc.mutate(l)
			_, err := CreateListingChanges(l, DeploymentTemplate{TemplateURL: tc.templateURL}, tc.urls)
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.want)
		})
	}
	_, err := CreateListingChanges(nil, DeploymentTemplate{TemplateURL: "t"}, listingURLs)
	require.Error(t, err)
}

func productEntity(t *testing.T, raw string) map[string]any {
	var entity map[string]any
	require.NoError(t, json.Unmarshal([]byte(raw), &entity))
	return entity
}

const quickLaunchOnlyEntity = `{
  "Description": {"Visibility": "Limited"},
  "Versions": [{"DeliveryOptions": [{
    "Id": "do-ql", "Type": "SoftwareRegistration", "Visibility": "Public",
    "FulfillmentUrl": "https://api.acme.example.com/v1/aws-marketplace/fulfillment",
    "QuickLaunchEnabled": true,
    "DeploymentTemplates": [{"TemplateUrl": "https://awsmp-cft.s3.amazonaws.com/abc/template.json"}]
  }]}]
}`

const settledDeliveryEntity = `{
  "Description": {"Visibility": "Limited"},
  "Versions": [{"DeliveryOptions": [
    {"Id": "do-plain", "Type": "SoftwareRegistration", "Visibility": "Public", "FulfillmentUrl": "https://api.acme.example.com/v1/aws-marketplace/fulfillment"},
    {
      "Id": "do-ql", "Type": "SoftwareRegistration", "Visibility": "Limited",
      "FulfillmentUrl": "https://api.acme.example.com/v1/aws-marketplace/fulfillment",
      "QuickLaunchEnabled": true,
      "Targeting": {"PositiveTargeting": {"BuyerAccounts": ["222222222222", "111111111111"]}},
      "DeploymentTemplates": [{"TemplateUrl": "https://awsmp-cft.s3.amazonaws.com/abc/template.json"}]
    }
  ]}]
}`

func TestListingDeliveryChanges(t *testing.T) {
	t.Run("new product gets a plain option and a limited quick launch", func(t *testing.T) {
		drift, changes := ListingDeliveryChanges("prod-acme", listingFixture(), productEntity(t, quickLaunchOnlyEntity), listingURLs)
		assert.Equal(t, []string{"AddDeliveryOptions/SaaSProduct@1.0", "UpdateDeliveryOptionsVisibility/SaaSProduct@1.0"}, changeTypes(changes))
		for _, c := range changes {
			assert.Equal(t, "prod-acme", c.EntityID)
		}
		fields := []string{}
		for _, d := range drift {
			fields = append(fields, d.Field)
		}
		assert.Equal(t, []string{"public_delivery_option", "quick_launch_visibility", "quick_launch_allowlist"}, fields)

		var vis map[string]any
		decode(t, changes[1].Details, &vis)
		assert.Equal(t, []any{map[string]any{
			"Id":               "do-ql",
			"TargetVisibility": "Limited",
			"Targeting":        map[string]any{"PositiveTargeting": map[string]any{"BuyerAccounts": []any{"111111111111", "222222222222"}}},
		}}, vis["DeliveryOptions"])
	})

	t.Run("settled product needs nothing", func(t *testing.T) {
		drift, changes := ListingDeliveryChanges("prod-acme", listingFixture(), productEntity(t, settledDeliveryEntity), listingURLs)
		assert.Empty(t, drift)
		assert.Empty(t, changes)
	})

	t.Run("allowlist change updates quick launch targeting", func(t *testing.T) {
		l := listingFixture()
		l.Allowlist = []string{"333333333333"}
		drift, changes := ListingDeliveryChanges("prod-acme", l, productEntity(t, settledDeliveryEntity), listingURLs)
		assert.Equal(t, []string{"UpdateDeliveryOptionsVisibility/SaaSProduct@1.0"}, changeTypes(changes))
		require.Len(t, drift, 1)
		assert.Equal(t, ListingDrift{Field: "quick_launch_allowlist", Expected: "333333333333", Live: "111111111111, 222222222222", DeliveryOptionID: "do-ql"}, drift[0])
	})

	t.Run("public product keeps quick launch visibility", func(t *testing.T) {
		entity := productEntity(t, settledDeliveryEntity)
		entity["Description"] = map[string]any{"Visibility": "Public"}
		l := listingFixture()
		l.Allowlist = []string{"333333333333"}
		drift, changes := ListingDeliveryChanges("prod-acme", l, entity, listingURLs)
		assert.Empty(t, drift)
		assert.Empty(t, changes)
	})
}

const liveProductEntity = `{
  "Description": {
    "ProductTitle": "Acme Enterprise",
    "ShortDescription": "Acme in your AWS account.",
    "LongDescription": "Acme runs in the buyer's AWS account.",
    "Highlights": ["Runs in your account"],
    "Categories": ["Infrastructure Software"],
    "Visibility": "Limited"
  },
  "SupportInformation": {"Description": "support@example.com"},
  "Targeting": {"PositiveTargeting": {"BuyerAccounts": ["111111111111", "222222222222"]}},
  "Dimensions": [{"Key": "installs", "Name": "Installs", "Unit": "Units"}]
}`

const liveOfferEntity = `{
  "Terms": [{"Type": "LegalTerm", "Documents": [{"Type": "StandardEula", "Version": "2022-07-14"}]}]
}`

func TestListingContentChanges(t *testing.T) {
	applied := AppliedListing{LogoURL: "https://acme-assets.s3.amazonaws.com/logo.png", EULA: StandardEULA}

	t.Run("in sync", func(t *testing.T) {
		drift, changes := ListingContentChanges("prod-acme", "offer-acme", listingFixture(), productEntity(t, liveProductEntity), productEntity(t, liveOfferEntity), applied)
		assert.Empty(t, drift)
		assert.Empty(t, changes)
	})

	t.Run("title drift updates information without the logo", func(t *testing.T) {
		l := listingFixture()
		l.Title = "Acme Enterprise Edition"
		drift, changes := ListingContentChanges("prod-acme", "offer-acme", l, productEntity(t, liveProductEntity), productEntity(t, liveOfferEntity), applied)
		assert.Equal(t, []ListingDrift{{Field: "title", Expected: "Acme Enterprise Edition", Live: "Acme Enterprise"}}, drift)
		require.Equal(t, []string{"UpdateInformation/SaaSProduct@1.0"}, changeTypes(changes))
		assert.Equal(t, "prod-acme", changes[0].EntityID)
		details := changes[0].Details.(map[string]any)
		assert.Equal(t, "Acme Enterprise Edition", details["ProductTitle"])
		assert.NotContains(t, details, "LogoUrl")
	})

	t.Run("logo compares against the applied value", func(t *testing.T) {
		l := listingFixture()
		l.LogoURL = "https://acme-assets.s3.amazonaws.com/logo-v2.png"
		drift, changes := ListingContentChanges("prod-acme", "offer-acme", l, productEntity(t, liveProductEntity), productEntity(t, liveOfferEntity), applied)
		assert.Equal(t, []ListingDrift{{Field: "logo_url", Expected: "https://acme-assets.s3.amazonaws.com/logo-v2.png", Live: "https://acme-assets.s3.amazonaws.com/logo.png"}}, drift)
		require.Len(t, changes, 1)
		assert.Equal(t, "https://acme-assets.s3.amazonaws.com/logo-v2.png", changes[0].Details.(map[string]any)["LogoUrl"])
	})

	t.Run("accounts aws adds to the allowlist are ignored", func(t *testing.T) {
		l := listingFixture()
		l.Allowlist = []string{"111111111111"}
		withApplied := AppliedListing{LogoURL: applied.LogoURL, EULA: applied.EULA, Allowlist: []string{"111111111111"}}
		drift, changes := ListingContentChanges("prod-acme", "offer-acme", l, productEntity(t, liveProductEntity), productEntity(t, liveOfferEntity), withApplied)
		assert.Empty(t, drift)
		assert.Empty(t, changes)
	})

	t.Run("account removed from config is removed from the allowlist", func(t *testing.T) {
		l := listingFixture()
		l.Allowlist = []string{"111111111111"}
		withApplied := AppliedListing{LogoURL: applied.LogoURL, EULA: applied.EULA, Allowlist: []string{"111111111111", "222222222222"}}
		drift, changes := ListingContentChanges("prod-acme", "offer-acme", l, productEntity(t, liveProductEntity), productEntity(t, liveOfferEntity), withApplied)
		assert.Equal(t, []ListingDrift{{Field: "allowlist", Expected: "111111111111", Live: "111111111111, 222222222222"}}, drift)
		require.Equal(t, []string{"UpdateTargeting/SaaSProduct@1.0"}, changeTypes(changes))
		assert.Equal(t, map[string]any{"BuyerAccounts": []string{"111111111111"}}, changes[0].Details.(map[string]any)["PositiveTargeting"])
	})

	t.Run("account added to config is added to the allowlist", func(t *testing.T) {
		l := listingFixture()
		l.Allowlist = []string{"111111111111", "333333333333"}
		drift, changes := ListingContentChanges("prod-acme", "offer-acme", l, productEntity(t, liveProductEntity), productEntity(t, liveOfferEntity), applied)
		assert.Equal(t, []ListingDrift{{Field: "allowlist", Expected: "111111111111, 333333333333", Live: "111111111111"}}, drift)
		assert.Equal(t, []string{"UpdateTargeting/SaaSProduct@1.0"}, changeTypes(changes))
	})

	t.Run("new dimension is added and priced", func(t *testing.T) {
		l := listingFixture()
		l.Pricing.Dimensions = append(l.Pricing.Dimensions, config.AWSMarketplaceListingPricingDimension{Key: "seats", Name: "Seats", Unit: "Users"})
		drift, changes := ListingContentChanges("prod-acme", "offer-acme", l, productEntity(t, liveProductEntity), productEntity(t, liveOfferEntity), applied)
		assert.Equal(t, []ListingDrift{{Field: "dimension.seats", Expected: "Seats"}}, drift)
		assert.Equal(t, []string{"AddDimensions/SaaSProduct@1.0", "UpdatePricingTerms/Offer@1.0"}, changeTypes(changes))
		assert.Len(t, changes[0].Details, 1)
		assert.Equal(t, "offer-acme", changes[1].EntityID)
	})

	t.Run("renamed dimension is updated", func(t *testing.T) {
		l := listingFixture()
		l.Pricing.Dimensions[0].Name = "Deployments"
		_, changes := ListingContentChanges("prod-acme", "offer-acme", l, productEntity(t, liveProductEntity), productEntity(t, liveOfferEntity), applied)
		assert.Equal(t, []string{"UpdateDimensions/SaaSProduct@1.0"}, changeTypes(changes))
	})

	t.Run("unit change and removal are reported only", func(t *testing.T) {
		l := listingFixture()
		l.Pricing.Dimensions = []config.AWSMarketplaceListingPricingDimension{{Key: "seats", Name: "Seats", Unit: "Users"}}
		product := productEntity(t, liveProductEntity)
		product["Dimensions"] = []any{
			map[string]any{"Key": "installs", "Name": "Installs", "Unit": "Units"},
			map[string]any{"Key": "seats", "Name": "Seats", "Unit": "Units"},
		}
		drift, changes := ListingContentChanges("prod-acme", "offer-acme", l, product, productEntity(t, liveOfferEntity), applied)
		assert.Equal(t, []ListingDrift{
			{Field: "dimension.installs", Live: "Installs"},
			{Field: "dimension.seats.unit", Expected: "Users", Live: "Units"},
		}, drift)
		assert.Empty(t, changes)
	})

	t.Run("custom eula", func(t *testing.T) {
		l := listingFixture()
		l.EULA = "https://example.com/eula.pdf"
		drift, changes := ListingContentChanges("prod-acme", "offer-acme", l, productEntity(t, liveProductEntity), productEntity(t, liveOfferEntity), applied)
		assert.Equal(t, []ListingDrift{{Field: "eula", Expected: "https://example.com/eula.pdf", Live: StandardEULA}}, drift)
		require.Equal(t, []string{"UpdateLegalTerms/Offer@1.0"}, changeTypes(changes))
		var legal map[string]any
		decode(t, changes[0].Details, &legal)
		assert.Equal(t, []any{map[string]any{"Type": "LegalTerm", "Documents": []any{map[string]any{"Type": "CustomEula", "Url": "https://example.com/eula.pdf"}}}}, legal["Terms"])
	})

	t.Run("applied custom eula is in sync even though AWS rewrites the URL", func(t *testing.T) {
		l := listingFixture()
		l.EULA = "https://example.com/eula.pdf"
		offer := productEntity(t, `{"Terms": [{"Type": "LegalTerm", "Documents": [{"Type": "CustomEula", "Url": "https://aws-mp-eula.s3.amazonaws.com/presigned"}]}]}`)
		drift, changes := ListingContentChanges("prod-acme", "offer-acme", l, productEntity(t, liveProductEntity), offer, AppliedListing{LogoURL: applied.LogoURL, EULA: l.EULA})
		assert.Empty(t, drift)
		assert.Empty(t, changes)
	})

	t.Run("no offer skips offer terms", func(t *testing.T) {
		l := listingFixture()
		l.EULA = "https://example.com/eula.pdf"
		drift, changes := ListingContentChanges("prod-acme", "", l, productEntity(t, liveProductEntity), nil, applied)
		assert.Empty(t, drift)
		assert.Empty(t, changes)
	})
}

func TestPublishListingChanges(t *testing.T) {
	changes := PublishListingChanges("prod-acme", "do-ql")
	assert.Equal(t, []string{"UpdateVisibility/SaaSProduct@1.0", "UpdateDeliveryOptionsVisibility/SaaSProduct@1.0"}, changeTypes(changes))
	assert.Equal(t, map[string]any{"TargetVisibility": "Public"}, changes[0].Details)
	var vis map[string]any
	decode(t, changes[1].Details, &vis)
	assert.Equal(t, []any{map[string]any{"Id": "do-ql", "TargetVisibility": "Public"}}, vis["DeliveryOptions"])

	assert.Len(t, PublishListingChanges("prod-acme", ""), 1)
}

func TestChangeSummary(t *testing.T) {
	got := changeSummary(catalogtypes.ChangeSummary{
		ChangeType: aws.String("CreateProduct"),
		ChangeName: aws.String(CreateProductChangeName),
		Entity:     &catalogtypes.Entity{Type: aws.String("SaaSProduct@1.0"), Identifier: aws.String("prod-acme@1")},
	})
	assert.Equal(t, ChangeSummary{ChangeType: "CreateProduct", ChangeName: CreateProductChangeName, EntityType: "SaaSProduct@1.0", EntityID: "prod-acme"}, got)

	cs := &ChangeSet{Changes: []ChangeSummary{got, {ChangeName: CreateOfferChangeName, EntityID: "offer-acme"}}}
	assert.Equal(t, "prod-acme", cs.EntityCreatedBy(CreateProductChangeName))
	assert.Equal(t, "offer-acme", cs.EntityCreatedBy(CreateOfferChangeName))
	assert.Empty(t, cs.EntityCreatedBy("missing"))
}

func TestChangeSetRequestToken(t *testing.T) {
	change := Change{ChangeType: "UpdateInformation", EntityType: saasProductEntityType, EntityID: "prod-acme", Details: map[string]any{"ProductTitle": "Acme"}}
	assert.Equal(t, ChangeRequestToken("nuon-lst-", "rev-1", change), ChangeSetRequestToken("nuon-lst-", "rev-1", []Change{change}))

	token := ChangeSetRequestToken("nuon-new-", "lst-1", []Change{change, change})
	assert.Len(t, token, 36)
	assert.Equal(t, token, ChangeSetRequestToken("nuon-new-", "lst-1", []Change{change, change}))
	assert.NotEqual(t, token, ChangeSetRequestToken("nuon-new-", "lst-2", []Change{change, change}))
}

package awsmarketplace

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/nuonco/nuon/pkg/config"
)

// quickLaunchPolicy is shown to buyers as the permissions they need to launch
// the install stack. It covers the resources the generated stack creates, matched
// by the suffixes and nuon- prefixes the compiler gives them, so a buyer can rename
// the stack.
//
//go:embed quick_launch_policy.json
var quickLaunchPolicyJSON []byte

var quickLaunchPolicy = mustCompactJSON(quickLaunchPolicyJSON)

func mustCompactJSON(raw []byte) string {
	var buf bytes.Buffer
	if err := json.Compact(&buf, raw); err != nil {
		panic(fmt.Sprintf("invalid embedded JSON: %v", err))
	}
	return buf.String()
}

const (
	offerEntityType = "Offer@1.0"

	CreateProductChangeName = "CreateProductChange"
	CreateOfferChangeName   = "CreateOfferChange"

	StandardEULA        = "standard"
	standardEULAVersion = "2022-07-14"

	ListingStackName = "nuon-install"

	ProductVisibilityPublic  = "Public"
	ProductVisibilityLimited = "Limited"

	listingContractDuration = "P12M"
	listingRefundPolicy     = "This offer is free. No charges apply."
	listingUsage            = "Choose Set up your account to create your install, then launch the CloudFormation template."
	listingTemplateDesc     = "Deploys the install into your AWS account."
)

var productRef = "$" + CreateProductChangeName + ".Entity.Identifier"

// AppliedListing is what Nuon last submitted for fields AWS rewrites on
// ingest, so they can't be compared against the live entity.
type AppliedListing struct {
	LogoURL   string
	EULA      string
	Allowlist []string
}

type ListingDrift struct {
	Field            string `json:"field"`
	Expected         string `json:"expected"`
	Live             string `json:"live"`
	DeliveryOptionID string `json:"delivery_option_id,omitempty"`
}

// CreateListingChanges builds the change set that creates the SaaS product with
// a Quick Launch delivery option, releases it as Limited, and attaches a free
// contract offer. AWS applies the whole change set or none of it.
func CreateListingChanges(l *config.AWSMarketplaceListingConfig, template DeploymentTemplate, urls DeliveryURLs) ([]Change, error) {
	if err := ValidateCreateListing(l, urls); err != nil {
		return nil, err
	}
	if template.TemplateURL == "" {
		return nil, fmt.Errorf("a staged Quick Launch template is required to create a listing")
	}
	templateTitle := template.Title
	if templateTitle == "" {
		templateTitle = l.Title
	}

	changes := []Change{
		{ChangeType: "CreateProduct", ChangeName: CreateProductChangeName, EntityType: saasProductEntityType, Details: map[string]any{}},
		productInformationChange(productRef, l, true),
		{ChangeType: "AddDeliveryOptions", EntityType: saasProductEntityType, EntityID: productRef, Details: map[string]any{
			"DeliveryOptions": []any{map[string]any{"Details": map[string]any{"SaaSUrlDeliveryOptionDetails": map[string]any{
				"FulfillmentUrl":     urls.FulfillmentURL,
				"LaunchUrl":          urls.LaunchURL,
				"QuickLaunchEnabled": true,
				"UsageInstructions":  listingUsage,
				"DeploymentTemplates": []any{map[string]any{
					"Title":       templateTitle,
					"Description": listingTemplateDesc,
					"IamPolicy":   quickLaunchPolicy,
					"CloudFormationDetails": map[string]any{
						"TemplateUrl":      template.TemplateURL,
						"DefaultStackName": ListingStackName,
					},
				}},
			}}}},
		}},
		{ChangeType: "AddDimensions", EntityType: saasProductEntityType, EntityID: productRef, Details: dimensionDocuments(l.Pricing.Dimensions)},
	}
	if len(l.Allowlist) > 0 {
		changes = append(changes, targetingChange(productRef, l.Allowlist))
	}
	offerRef := "$" + CreateOfferChangeName + ".Entity.Identifier"
	changes = append(changes,
		Change{ChangeType: "ReleaseProduct", EntityType: saasProductEntityType, EntityID: productRef, Details: map[string]any{}},
		Change{ChangeType: "CreateOffer", ChangeName: CreateOfferChangeName, EntityType: offerEntityType, Details: map[string]any{"ProductId": productRef}},
		pricingChange(offerRef, l.Pricing.Dimensions),
		legalTermsChange(offerRef, l.EULA),
		Change{ChangeType: "UpdateSupportTerms", EntityType: offerEntityType, EntityID: offerRef, Details: map[string]any{
			"Terms": []any{map[string]any{"Type": "SupportTerm", "RefundPolicy": listingRefundPolicy}},
		}},
		Change{ChangeType: "UpdateInformation", EntityType: offerEntityType, EntityID: offerRef, Details: map[string]any{
			"Name":        l.Title,
			"Description": l.ShortDescription,
		}},
		Change{ChangeType: "UpdateRenewalTerms", EntityType: offerEntityType, EntityID: offerRef, Details: map[string]any{
			"Terms": []any{map[string]any{"Type": "RenewalTerm"}},
		}},
		Change{ChangeType: "ReleaseOffer", EntityType: offerEntityType, EntityID: offerRef, Details: map[string]any{}},
	)
	return changes, nil
}

// ValidateCreateListing checks everything CreateListingChanges needs besides the
// staged template, so a listing that cannot be created fails before staging.
func ValidateCreateListing(l *config.AWSMarketplaceListingConfig, urls DeliveryURLs) error {
	if l == nil {
		return fmt.Errorf("aws_marketplace has no listing block")
	}
	if err := l.Validate(); err != nil {
		return err
	}
	if urls.FulfillmentURL == "" || urls.LaunchURL == "" {
		return fmt.Errorf("fulfillment and launch URLs are required to create a listing")
	}
	return nil
}

// ListingDeliveryChanges adds the plain delivery option AWS requires to be the
// product's one public option, and keeps the Quick Launch option Limited to the
// allowlist until the listing is published. Making the Quick Launch option
// public sends the product to a review that takes days.
func ListingDeliveryChanges(productID string, l *config.AWSMarketplaceListingConfig, entity map[string]any, urls DeliveryURLs) ([]ListingDrift, []Change) {
	var drift []ListingDrift
	var changes []Change
	if len(saasURLDeliveryOptions(entity)) == 0 {
		drift = append(drift, ListingDrift{Field: "public_delivery_option", Expected: "present", Live: "missing"})
		changes = append(changes, Change{ChangeType: "AddDeliveryOptions", EntityType: saasProductEntityType, EntityID: productID, Details: map[string]any{
			"DeliveryOptions": []any{map[string]any{"Details": map[string]any{"SaaSUrlDeliveryOptionDetails": map[string]any{
				"FulfillmentUrl": urls.FulfillmentURL,
				"LaunchUrl":      urls.LaunchURL,
			}}}},
		}})
	}
	if ProductVisibility(entity) == ProductVisibilityPublic {
		return drift, changes
	}
	ql, err := quickLaunchDeliveryOption(entity, "")
	if err != nil {
		return drift, changes
	}
	id, _ := ql["Id"].(string)
	visibility, _ := ql["Visibility"].(string)
	live := buyerAccounts(ql["Targeting"])
	// AWS cannot clear targeting, so an empty allowlist leaves it as it is
	// instead of resubmitting the same change on every reconcile.
	allowlistMatches := len(l.Allowlist) == 0 || sameAccounts(live, l.Allowlist)
	if visibility == ProductVisibilityLimited && allowlistMatches {
		return drift, changes
	}
	if visibility != ProductVisibilityLimited {
		drift = append(drift, ListingDrift{Field: "quick_launch_visibility", Expected: ProductVisibilityLimited, Live: visibility, DeliveryOptionID: id})
	}
	if !allowlistMatches {
		drift = append(drift, ListingDrift{Field: "quick_launch_allowlist", Expected: strings.Join(sorted(l.Allowlist), ", "), Live: strings.Join(sorted(live), ", "), DeliveryOptionID: id})
	}
	opt := map[string]any{"Id": id, "TargetVisibility": ProductVisibilityLimited}
	if len(l.Allowlist) > 0 {
		opt["Targeting"] = map[string]any{"PositiveTargeting": map[string]any{"BuyerAccounts": sorted(l.Allowlist)}}
	}
	changes = append(changes, Change{ChangeType: "UpdateDeliveryOptionsVisibility", EntityType: saasProductEntityType, EntityID: productID, Details: map[string]any{
		"DeliveryOptions": []any{opt},
	}})
	return drift, changes
}

// ListingContentChanges compares the listing config with the live product and offer and
// returns the changes that bring AWS in line. Dimensions removed from config and
// unit changes are reported but not applied: AWS does not let a dimension's unit
// change, and removing one would break existing agreements.
func ListingContentChanges(productID, offerID string, l *config.AWSMarketplaceListingConfig, product, offer map[string]any, applied AppliedListing) ([]ListingDrift, []Change) {
	var drift []ListingDrift
	var changes []Change

	desc, _ := product["Description"].(map[string]any)
	support, _ := product["SupportInformation"].(map[string]any)
	info := false
	compare := func(field, expected, live string) {
		if expected != live {
			drift = append(drift, ListingDrift{Field: field, Expected: expected, Live: live})
			info = true
		}
	}
	compare("title", l.Title, str(desc["ProductTitle"]))
	compare("short_description", l.ShortDescription, str(desc["ShortDescription"]))
	compare("long_description", l.LongDescription, str(desc["LongDescription"]))
	compare("highlights", strings.Join(l.Highlights, "\n"), strings.Join(strs(desc["Highlights"]), "\n"))
	compare("categories", strings.Join(l.Categories, ", "), strings.Join(strs(desc["Categories"]), ", "))
	compare("support", supportDescription(l), str(support["Description"]))
	logo := l.LogoURL != "" && l.LogoURL != applied.LogoURL
	if logo {
		drift = append(drift, ListingDrift{Field: "logo_url", Expected: l.LogoURL, Live: applied.LogoURL})
		info = true
	}
	if info {
		changes = append(changes, productInformationChange(productID, l, logo))
	}

	if live, ok := allowlistDrift(l.Allowlist, applied.Allowlist, buyerAccounts(product["Targeting"])); len(l.Allowlist) > 0 && ok {
		drift = append(drift, ListingDrift{Field: "allowlist", Expected: strings.Join(sorted(l.Allowlist), ", "), Live: strings.Join(live, ", ")})
		changes = append(changes, targetingChange(productID, l.Allowlist))
	}

	liveDims := map[string]map[string]any{}
	for _, raw := range asSlice(product["Dimensions"]) {
		if d, ok := raw.(map[string]any); ok {
			liveDims[str(d["Key"])] = d
		}
	}
	var added, renamed []config.AWSMarketplaceListingPricingDimension
	for _, d := range l.Pricing.Dimensions {
		live, ok := liveDims[d.Key]
		switch {
		case !ok:
			drift = append(drift, ListingDrift{Field: "dimension." + d.Key, Expected: d.Name, Live: ""})
			added = append(added, d)
		case str(live["Name"]) != d.Name:
			drift = append(drift, ListingDrift{Field: "dimension." + d.Key + ".name", Expected: d.Name, Live: str(live["Name"])})
			renamed = append(renamed, d)
		}
		if ok && str(live["Unit"]) != d.Unit {
			drift = append(drift, ListingDrift{Field: "dimension." + d.Key + ".unit", Expected: d.Unit, Live: str(live["Unit"])})
		}
	}
	for key, live := range liveDims {
		if !slices.ContainsFunc(l.Pricing.Dimensions, func(d config.AWSMarketplaceListingPricingDimension) bool { return d.Key == key }) {
			drift = append(drift, ListingDrift{Field: "dimension." + key, Expected: "", Live: str(live["Name"])})
		}
	}
	if len(added) > 0 {
		changes = append(changes, Change{ChangeType: "AddDimensions", EntityType: saasProductEntityType, EntityID: productID, Details: dimensionDocuments(added)})
	}
	if len(renamed) > 0 {
		changes = append(changes, Change{ChangeType: "UpdateDimensions", EntityType: saasProductEntityType, EntityID: productID, Details: dimensionDocuments(renamed)})
	}

	if offerID != "" && offer != nil {
		if len(added) > 0 {
			changes = append(changes, pricingChange(offerID, l.Pricing.Dimensions))
		}
		expected := l.EULA
		if expected == "" {
			expected = StandardEULA
		}
		if live := offerEULA(offer, applied); live != expected {
			drift = append(drift, ListingDrift{Field: "eula", Expected: expected, Live: live})
			changes = append(changes, legalTermsChange(offerID, l.EULA))
		}
	}
	return sortDrift(drift), changes
}

// PublishListingChanges asks AWS to make the product and its Quick Launch option
// public. AWS reviews the request before buyers outside the allowlist see it.
func PublishListingChanges(productID, quickLaunchDeliveryOptionID string) []Change {
	changes := []Change{{ChangeType: "UpdateVisibility", EntityType: saasProductEntityType, EntityID: productID, Details: map[string]any{
		"TargetVisibility": ProductVisibilityPublic,
	}}}
	if quickLaunchDeliveryOptionID != "" {
		changes = append(changes, Change{ChangeType: "UpdateDeliveryOptionsVisibility", EntityType: saasProductEntityType, EntityID: productID, Details: map[string]any{
			"DeliveryOptions": []any{map[string]any{"Id": quickLaunchDeliveryOptionID, "TargetVisibility": ProductVisibilityPublic}},
		}})
	}
	return changes
}

func ProductVisibility(entity map[string]any) string {
	desc, _ := entity["Description"].(map[string]any)
	return str(desc["Visibility"])
}

func productInformationChange(entityID string, l *config.AWSMarketplaceListingConfig, includeLogo bool) Change {
	details := map[string]any{
		"ProductTitle":        l.Title,
		"ShortDescription":    l.ShortDescription,
		"LongDescription":     l.LongDescription,
		"Highlights":          nonNil(l.Highlights),
		"Categories":          nonNil(l.Categories),
		"SearchKeywords":      searchKeywords(l),
		"SupportDescription":  supportDescription(l),
		"AdditionalResources": []any{},
	}
	if includeLogo && l.LogoURL != "" {
		details["LogoUrl"] = l.LogoURL
	}
	return Change{ChangeType: "UpdateInformation", EntityType: saasProductEntityType, EntityID: entityID, Details: details}
}

func targetingChange(entityID string, allowlist []string) Change {
	return Change{ChangeType: "UpdateTargeting", EntityType: saasProductEntityType, EntityID: entityID, Details: map[string]any{
		"PositiveTargeting": map[string]any{"BuyerAccounts": sorted(allowlist)},
	}}
}

func dimensionDocuments(dims []config.AWSMarketplaceListingPricingDimension) []any {
	out := make([]any, 0, len(dims))
	for _, d := range dims {
		out = append(out, map[string]any{
			"Key":         d.Key,
			"Name":        d.Name,
			"Description": d.Name,
			"Unit":        d.Unit,
			"Types":       []string{"Entitled"},
		})
	}
	return out
}

func pricingChange(offerID string, dims []config.AWSMarketplaceListingPricingDimension) Change {
	rates := make([]any, 0, len(dims))
	for _, d := range dims {
		rates = append(rates, map[string]any{"DimensionKey": d.Key, "Price": fmt.Sprintf("%d.00", d.Price12Month)})
	}
	return Change{ChangeType: "UpdatePricingTerms", EntityType: offerEntityType, EntityID: offerID, Details: map[string]any{
		"PricingModel": "Free",
		"Terms": []any{map[string]any{
			"Type":         "ConfigurableUpfrontPricingTerm",
			"CurrencyCode": "USD",
			"RateCards": []any{map[string]any{
				"Selector":    map[string]any{"Type": "Duration", "Value": listingContractDuration},
				"Constraints": map[string]any{"MultipleDimensionSelection": "Allowed", "QuantityConfiguration": "Allowed"},
				"RateCard":    rates,
			}},
		}},
	}}
}

func legalTermsChange(offerID, eula string) Change {
	doc := map[string]any{"Type": "StandardEula", "Version": standardEULAVersion}
	if eula != "" && eula != StandardEULA {
		doc = map[string]any{"Type": "CustomEula", "Url": eula}
	}
	return Change{ChangeType: "UpdateLegalTerms", EntityType: offerEntityType, EntityID: offerID, Details: map[string]any{
		"Terms": []any{map[string]any{"Type": "LegalTerm", "Documents": []any{doc}}},
	}}
}

// offerEULA reports the live EULA as standard, or as the custom URL Nuon last
// submitted, because AWS serves custom EULAs from its own presigned URL.
func offerEULA(offer map[string]any, applied AppliedListing) string {
	for _, raw := range asSlice(offer["Terms"]) {
		term, ok := raw.(map[string]any)
		if !ok || term["Type"] != "LegalTerm" {
			continue
		}
		for _, rawDoc := range asSlice(term["Documents"]) {
			doc, ok := rawDoc.(map[string]any)
			if !ok {
				continue
			}
			switch doc["Type"] {
			case "StandardEula":
				return StandardEULA
			case "CustomEula":
				if applied.EULA != "" && applied.EULA != StandardEULA {
					return applied.EULA
				}
				return "custom"
			}
		}
	}
	return ""
}

func supportDescription(l *config.AWSMarketplaceListingConfig) string {
	if s := strings.TrimSpace(l.Support); s != "" {
		return s
	}
	return "Contact the seller for support."
}

func searchKeywords(l *config.AWSMarketplaceListingConfig) []string {
	out := []string{}
	for _, c := range l.Categories {
		if k := strings.ToLower(c); !slices.Contains(out, k) {
			out = append(out, k)
		}
	}
	return out
}

func buyerAccounts(targeting any) []string {
	t, _ := targeting.(map[string]any)
	positive, _ := t["PositiveTargeting"].(map[string]any)
	return strs(positive["BuyerAccounts"])
}

// allowlistDrift ignores accounts AWS adds to the product targeting on its own.
// It reports drift when a configured account is missing, or when an account
// Nuon applied earlier and has since been removed from config is still live.
// The returned live list only holds accounts Nuon knows about.
func allowlistDrift(desired, applied, live []string) ([]string, bool) {
	var known []string
	for _, a := range sorted(live) {
		if slices.Contains(desired, a) || slices.Contains(applied, a) {
			known = append(known, a)
		}
	}
	for _, a := range desired {
		if !slices.Contains(live, a) {
			return known, true
		}
	}
	for _, a := range known {
		if !slices.Contains(desired, a) {
			return known, true
		}
	}
	return known, false
}

func sameAccounts(a, b []string) bool {
	return slices.Equal(sorted(a), sorted(b))
}

func sorted(in []string) []string {
	out := append([]string{}, in...)
	slices.Sort(out)
	return slices.Compact(out)
}

func nonNil(in []string) []string {
	if in == nil {
		return []string{}
	}
	return in
}

func str(v any) string {
	s, _ := v.(string)
	return s
}

func strs(v any) []string {
	var out []string
	for _, raw := range asSlice(v) {
		if s, ok := raw.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func sortDrift(drift []ListingDrift) []ListingDrift {
	slices.SortStableFunc(drift, func(a, b ListingDrift) int { return strings.Compare(a.Field, b.Field) })
	return drift
}

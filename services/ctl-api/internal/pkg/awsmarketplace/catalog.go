package awsmarketplace

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/marketplacecatalog"
	catalogtypes "github.com/aws/aws-sdk-go-v2/service/marketplacecatalog/types"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
)

const (
	ChangeSetSucceeded = "SUCCEEDED"
	ChangeSetFailed    = "FAILED"
	ChangeSetCancelled = "CANCELLED"

	containerProductEntityType = "ContainerProduct@1.0"
	saasProductEntityType      = "SaaSProduct@1.0"
	cloudFormationTemplateType = "CloudFormation@1.0"

	FulfillmentPath = "/v1/aws-marketplace/fulfillment"
	LaunchPath      = "/v1/aws-marketplace/launch"

	AgreementCheckPath = "/v1/aws-marketplace/agreement-check"
)

type DeliveryURLs struct {
	FulfillmentURL string
	LaunchURL      string
}

func PlaneDeliveryURLs(publicAPIURL string) DeliveryURLs {
	base := strings.TrimRight(publicAPIURL, "/")
	return DeliveryURLs{FulfillmentURL: base + FulfillmentPath, LaunchURL: base + LaunchPath}
}

var DefaultContainerCompatibleServices = []string{"ECS", "EKS"}

type Change struct {
	ChangeType string
	// ChangeName lets later changes in the same change set reference the
	// entity this change creates, as $<ChangeName>.Entity.Identifier.
	ChangeName string `json:"ChangeName,omitempty"`
	EntityType string
	EntityID   string
	Details    any
}

type ChangeSet struct {
	ID                 string          `json:"id"`
	Name               string          `json:"name,omitempty"`
	Status             string          `json:"status"`
	FailureCode        string          `json:"failure_code,omitempty"`
	FailureDescription string          `json:"failure_description,omitempty"`
	Errors             []string        `json:"errors,omitempty"`
	ErrorDetails       []ErrorDetail   `json:"error_details,omitempty"`
	Changes            []ChangeSummary `json:"changes,omitempty"`
}

type ChangeSummary struct {
	ChangeType string `json:"change_type"`
	ChangeName string `json:"change_name,omitempty"`
	EntityType string `json:"entity_type,omitempty"`
	EntityID   string `json:"entity_id,omitempty"`
}

// EntityCreatedBy returns the ID of the entity created by the named change.
func (c *ChangeSet) EntityCreatedBy(changeName string) string {
	for _, ch := range c.Changes {
		if ch.ChangeName == changeName {
			return ch.EntityID
		}
	}
	return ""
}

type ErrorDetail struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (c *ChangeSet) Done() bool {
	switch c.Status {
	case ChangeSetSucceeded, ChangeSetFailed, ChangeSetCancelled:
		return true
	}
	return false
}

type CatalogClient interface {
	StartChangeSet(ctx context.Context, name, requestToken string, changes []Change) (string, error)
	DescribeChangeSet(ctx context.Context, id string) (*ChangeSet, error)
	DescribeEntity(ctx context.Context, entityID string) (map[string]any, error)
	DescribeEntityRevision(ctx context.Context, entityID string) (map[string]any, string, error)
}

// IsResourceInUse reports whether AWS rejected a change set because another one
// is still running on the same entity.
func IsResourceInUse(err error) bool {
	var inUse *catalogtypes.ResourceInUseException
	return errors.As(err, &inUse)
}

func IsValidation(err error) bool {
	var invalid *catalogtypes.ValidationException
	return errors.As(err, &invalid)
}

func NewCatalog(cfg aws.Config) CatalogClient {
	cfg = cfg.Copy()
	cfg.Region = Region
	return &catalog{client: marketplacecatalog.NewFromConfig(cfg)}
}

type catalog struct {
	client *marketplacecatalog.Client
}

func (c *catalog) StartChangeSet(ctx context.Context, name, requestToken string, changes []Change) (string, error) {
	input := &marketplacecatalog.StartChangeSetInput{
		Catalog:       aws.String(Catalog),
		ChangeSetName: aws.String(name),
	}
	if requestToken != "" {
		input.ClientRequestToken = aws.String(requestToken)
	}
	for _, ch := range changes {
		details, err := json.Marshal(ch.Details)
		if err != nil {
			return "", fmt.Errorf("unable to encode %s details: %w", ch.ChangeType, err)
		}
		change := catalogtypes.Change{
			ChangeType: aws.String(ch.ChangeType),
			Entity:     &catalogtypes.Entity{Type: aws.String(ch.EntityType)},
			Details:    aws.String(string(details)),
		}
		if ch.EntityID != "" {
			change.Entity.Identifier = aws.String(ch.EntityID)
		}
		if ch.ChangeName != "" {
			change.ChangeName = aws.String(ch.ChangeName)
		}
		input.ChangeSet = append(input.ChangeSet, change)
	}
	out, err := c.client.StartChangeSet(ctx, input)
	if err != nil {
		return "", fmt.Errorf("unable to start change set: %w", err)
	}
	return aws.ToString(out.ChangeSetId), nil
}

func (c *catalog) DescribeChangeSet(ctx context.Context, id string) (*ChangeSet, error) {
	out, err := c.client.DescribeChangeSet(ctx, &marketplacecatalog.DescribeChangeSetInput{
		Catalog:     aws.String(Catalog),
		ChangeSetId: aws.String(id),
	})
	if err != nil {
		return nil, fmt.Errorf("unable to describe change set %s: %w", id, err)
	}
	cs := &ChangeSet{
		ID:                 aws.ToString(out.ChangeSetId),
		Name:               aws.ToString(out.ChangeSetName),
		Status:             string(out.Status),
		FailureCode:        string(out.FailureCode),
		FailureDescription: aws.ToString(out.FailureDescription),
	}
	for _, ch := range out.ChangeSet {
		cs.Changes = append(cs.Changes, changeSummary(ch))
		for _, e := range ch.ErrorDetailList {
			code, msg := aws.ToString(e.ErrorCode), aws.ToString(e.ErrorMessage)
			cs.Errors = append(cs.Errors, strings.TrimSpace(code+": "+msg))
			cs.ErrorDetails = append(cs.ErrorDetails, ErrorDetail{Code: code, Message: msg})
		}
	}
	return cs, nil
}

// changeSummary drops the "@revision" suffix AWS appends to entity identifiers.
func changeSummary(ch catalogtypes.ChangeSummary) ChangeSummary {
	summary := ChangeSummary{
		ChangeType: aws.ToString(ch.ChangeType),
		ChangeName: aws.ToString(ch.ChangeName),
	}
	if ch.Entity != nil {
		summary.EntityType = aws.ToString(ch.Entity.Type)
		summary.EntityID, _, _ = strings.Cut(aws.ToString(ch.Entity.Identifier), "@")
	}
	return summary
}

func (c *catalog) DescribeEntity(ctx context.Context, entityID string) (map[string]any, error) {
	details, _, err := c.DescribeEntityRevision(ctx, entityID)
	return details, err
}

// DescribeEntityRevision also returns the entity's last modified time, which
// changes every time a change set is applied to it.
func (c *catalog) DescribeEntityRevision(ctx context.Context, entityID string) (map[string]any, string, error) {
	out, err := c.client.DescribeEntity(ctx, &marketplacecatalog.DescribeEntityInput{
		Catalog:  aws.String(Catalog),
		EntityId: aws.String(entityID),
	})
	if err != nil {
		return nil, "", fmt.Errorf("unable to describe entity %s: %w", entityID, err)
	}
	var details map[string]any
	if err := json.Unmarshal([]byte(aws.ToString(out.Details)), &details); err != nil {
		return nil, "", fmt.Errorf("unable to decode entity %s details: %w", entityID, err)
	}
	return details, aws.ToString(out.LastModifiedDate), nil
}

// ChangeRequestToken keys a change set on the change and the entity revision it
// was computed from. Resubmitting before AWS applies it returns the same change
// set; once the entity changes, the same change gets a new token, so drift back
// to an earlier state is corrected instead of matching an old change set.
func ChangeRequestToken(prefix, revision string, change Change) string {
	return ChangeSetRequestToken(prefix, revision, []Change{change})
}

func ChangeSetRequestToken(prefix, revision string, changes []Change) string {
	var data []byte
	if len(changes) == 1 {
		data, _ = json.Marshal(changes[0])
	} else {
		data, _ = json.Marshal(changes)
	}
	sum := sha256.Sum256(append([]byte(revision+"\x00"), data...))
	return prefix + hex.EncodeToString(sum[:])[:36-len(prefix)]
}

type ContainerVersion struct {
	Version            string
	ReleaseNotes       string
	DeliveryTitle      string
	Description        string
	UsageInstructions  string
	Images             []string
	CompatibleServices []string
}

func ContainerVersionChange(productID string, v ContainerVersion) (Change, error) {
	if productID == "" {
		return Change{}, fmt.Errorf("container product ID is required")
	}
	if v.Version == "" {
		return Change{}, fmt.Errorf("version is required")
	}
	if len(v.Images) == 0 {
		return Change{}, fmt.Errorf("at least one image is required")
	}
	for _, img := range v.Images {
		if !strings.HasPrefix(img, app.AWSMarketplaceECRDomain+"/") {
			return Change{}, fmt.Errorf("image %s is not in the AWS Marketplace registry %s", img, app.AWSMarketplaceECRDomain)
		}
		if tag := marketplaceImageTag(img); tag == "" || strings.EqualFold(tag, "latest") {
			return Change{}, fmt.Errorf("image %s needs a version tag: AWS Marketplace rejects images without a tag or tagged latest", img)
		}
	}
	services := v.CompatibleServices
	if len(services) == 0 {
		services = DefaultContainerCompatibleServices
	}
	releaseNotes := v.ReleaseNotes
	if releaseNotes == "" {
		releaseNotes = "Release " + v.Version
	}
	title := v.DeliveryTitle
	if title == "" {
		title = "Container images"
	}
	description := v.Description
	if description == "" {
		description = "Images pulled by digest into the buyer account."
	}
	usage := v.UsageInstructions
	if usage == "" {
		usage = "Subscribe to this add-on alongside the SaaS listing, then launch the CloudFormation stack from Quick Launch."
	}
	return Change{
		ChangeType: "AddDeliveryOptions",
		EntityType: containerProductEntityType,
		EntityID:   productID,
		Details: map[string]any{
			"Version": map[string]any{
				"VersionTitle": v.Version,
				"ReleaseNotes": releaseNotes,
			},
			"DeliveryOptions": []any{
				map[string]any{
					"DeliveryOptionTitle": title,
					"Details": map[string]any{
						"EcrDeliveryOptionDetails": map[string]any{
							"ContainerImages":    v.Images,
							"CompatibleServices": services,
							"Description":        description,
							"UsageInstructions":  usage,
						},
					},
				},
			},
		},
	}, nil
}

const MaxQuickLaunchTemplates = 20

type DeploymentTemplate struct {
	Title       string
	TemplateURL string
}

type TemplateLimitError struct {
	DeliveryOptionID string
	Count            int
}

func (e *TemplateLimitError) Error() string {
	return fmt.Sprintf("delivery option %s already lists %d templates, the AWS Marketplace limit is %d", e.DeliveryOptionID, e.Count, MaxQuickLaunchTemplates)
}

// QuickLaunchTemplateChange lists a new template first on the SaaS product's
// Quick Launch delivery option and points it at the given delivery URLs.
// UpdateDeliveryOptions replaces the option's details, so everything else is
// carried over from the live entity, as is any delivery URL left empty.
func QuickLaunchTemplateChange(productID, deliveryOptionID string, add *DeploymentTemplate, urls DeliveryURLs, entity map[string]any) (Change, string, error) {
	return QuickLaunchTemplateChangeRetiring(productID, deliveryOptionID, add, nil, urls, entity)
}

// QuickLaunchTemplateChangeRetiring is QuickLaunchTemplateChange that also
// removes the listed templates with the given titles in the same change set,
// which frees slots under the template limit before the new one is counted.
func QuickLaunchTemplateChangeRetiring(productID, deliveryOptionID string, add *DeploymentTemplate, retire []string, urls DeliveryURLs, entity map[string]any) (Change, string, error) {
	opt, err := quickLaunchDeliveryOption(entity, deliveryOptionID)
	if err != nil {
		return Change{}, "", err
	}
	id, _ := opt["Id"].(string)

	retiring := map[string]bool{}
	for _, title := range retire {
		retiring[title] = true
	}
	var live []map[string]any
	for _, tpl := range liveDeploymentTemplates(opt) {
		if t, _ := tpl["Title"].(string); t != "" && retiring[t] {
			delete(retiring, t)
			continue
		}
		live = append(live, tpl)
	}
	for title := range retiring {
		return Change{}, "", fmt.Errorf("delivery option %s does not list a template titled %q", id, title)
	}
	var first map[string]any
	for _, tpl := range live {
		if isCloudFormationTemplate(tpl) {
			first = tpl
			break
		}
	}
	if first == nil {
		return Change{}, "", fmt.Errorf("delivery option %s has no CloudFormation template", id)
	}

	templates := make([]any, 0, len(live)+1)
	if add != nil {
		if len(live) >= MaxQuickLaunchTemplates {
			return Change{}, "", &TemplateLimitError{DeliveryOptionID: id, Count: len(live)}
		}
		cfn := map[string]any{"TemplateUrl": add.TemplateURL}
		if name, ok := first["DefaultStackName"]; ok {
			cfn["DefaultStackName"] = name
		}
		tpl := map[string]any{"Title": add.Title, "IamPolicy": quickLaunchPolicy, "CloudFormationDetails": cfn}
		if v, ok := first["Description"]; ok {
			tpl["Description"] = v
		}
		templates = append(templates, tpl)
	}
	for _, tpl := range live {
		templates = append(templates, carryOverTemplate(tpl))
	}
	return deliveryOptionTemplatesChange(productID, id, opt, templates, urls), id, nil
}

func RetireQuickLaunchTemplateChange(productID, deliveryOptionID, title string, entity map[string]any) (Change, error) {
	opt, err := quickLaunchDeliveryOption(entity, deliveryOptionID)
	if err != nil {
		return Change{}, err
	}
	id, _ := opt["Id"].(string)

	live := liveDeploymentTemplates(opt)
	templates := make([]any, 0, len(live))
	removed := 0
	for _, tpl := range live {
		if t, _ := tpl["Title"].(string); t == title {
			removed++
			continue
		}
		templates = append(templates, carryOverTemplate(tpl))
	}
	switch {
	case removed == 0:
		return Change{}, fmt.Errorf("delivery option %s does not list a template titled %q", id, title)
	case removed > 1:
		return Change{}, fmt.Errorf("delivery option %s lists %d templates titled %q", id, removed, title)
	case len(templates) == 0:
		return Change{}, fmt.Errorf("template %q is the only one delivery option %s lists", title, id)
	}
	return deliveryOptionTemplatesChange(productID, id, opt, templates, DeliveryURLs{}), nil
}

func QuickLaunchTemplates(entity map[string]any, deliveryOptionID string) (string, []DeploymentTemplate, error) {
	opt, err := quickLaunchDeliveryOption(entity, deliveryOptionID)
	if err != nil {
		return "", nil, err
	}
	id, _ := opt["Id"].(string)
	var out []DeploymentTemplate
	for _, tpl := range liveDeploymentTemplates(opt) {
		t := DeploymentTemplate{}
		t.Title, _ = tpl["Title"].(string)
		t.TemplateURL, _ = tpl["TemplateUrl"].(string)
		out = append(out, t)
	}
	return id, out, nil
}

func liveDeploymentTemplates(opt map[string]any) []map[string]any {
	var out []map[string]any
	for _, raw := range asSlice(opt["DeploymentTemplates"]) {
		if tpl, ok := raw.(map[string]any); ok {
			out = append(out, tpl)
		}
	}
	return out
}

func isCloudFormationTemplate(tpl map[string]any) bool {
	t, _ := tpl["Type"].(string)
	return t == cloudFormationTemplateType || t == ""
}

func carryOverTemplate(tpl map[string]any) map[string]any {
	cfn := map[string]any{"TemplateUrl": tpl["TemplateUrl"]}
	if name, ok := tpl["DefaultStackName"]; ok {
		cfn["DefaultStackName"] = name
	}
	out := map[string]any{"CloudFormationDetails": cfn}
	for _, k := range []string{"Title", "Description", "IamPolicy"} {
		if v, ok := tpl[k]; ok {
			out[k] = v
		}
	}
	return out
}

func deliveryOptionTemplatesChange(productID, id string, opt map[string]any, templates []any, urls DeliveryURLs) Change {
	details := map[string]any{"DeploymentTemplates": templates}
	for _, k := range []string{"LaunchUrl", "FulfillmentUrl", "UsageInstructions"} {
		if v, ok := opt[k]; ok {
			details[k] = v
		}
	}
	if urls.FulfillmentURL != "" {
		details["FulfillmentUrl"] = urls.FulfillmentURL
	}
	if urls.LaunchURL != "" {
		details["LaunchUrl"] = urls.LaunchURL
	}
	return Change{
		ChangeType: "UpdateDeliveryOptions",
		EntityType: saasProductEntityType,
		EntityID:   productID,
		Details: map[string]any{"DeliveryOptions": []any{
			map[string]any{"Id": id, "Details": map[string]any{"SaaSUrlDeliveryOptionDetails": details}},
		}},
	}
}

// FulfillmentURLChange points the first plain SaaS URL delivery option that
// still has a stale fulfillment or launch URL at the plane. AWS Marketplace rejects an
// UpdateDeliveryOptions document that carries more than one option, so each
// option is updated in its own change set.
func FulfillmentURLChange(productID string, entity map[string]any, urls DeliveryURLs) (Change, bool) {
	if urls.FulfillmentURL == "" {
		return Change{}, false
	}
	for _, other := range saasURLDeliveryOptions(entity) {
		id, _ := other["Id"].(string)
		fulfillment, _ := other["FulfillmentUrl"].(string)
		launch, _ := other["LaunchUrl"].(string)
		staleLaunch := launch != "" && urls.LaunchURL != "" && launch != urls.LaunchURL
		if id == "" || fulfillment == urls.FulfillmentURL && !staleLaunch {
			continue
		}
		// UpdateDeliveryOptions replaces the option's details, so the fields
		// this change does not own are carried over from the live option.
		details := map[string]any{"FulfillmentUrl": urls.FulfillmentURL}
		if v, ok := other["UsageInstructions"]; ok {
			details["UsageInstructions"] = v
		}
		if launch != "" {
			details["LaunchUrl"] = launch
			if urls.LaunchURL != "" {
				details["LaunchUrl"] = urls.LaunchURL
			}
		}
		return Change{
			ChangeType: "UpdateDeliveryOptions",
			EntityType: saasProductEntityType,
			EntityID:   productID,
			Details: map[string]any{"DeliveryOptions": []any{
				map[string]any{"Id": id, "Details": map[string]any{"SaaSUrlDeliveryOptionDetails": details}},
			}},
		}, true
	}
	return Change{}, false
}

// QuickLaunchURLsMatch reports whether the Quick Launch option already serves
// the plane's delivery URLs.
func QuickLaunchURLsMatch(entity map[string]any, deliveryOptionID string, urls DeliveryURLs) (bool, error) {
	opt, err := quickLaunchDeliveryOption(entity, deliveryOptionID)
	if err != nil {
		return false, err
	}
	fulfillment, _ := opt["FulfillmentUrl"].(string)
	launch, _ := opt["LaunchUrl"].(string)
	return fulfillment == urls.FulfillmentURL && launch == urls.LaunchURL, nil
}

// CurrentQuickLaunchTemplateURL returns the template URL AWS Marketplace
// serves today. Marketplace copies submitted templates into its own bucket.
func CurrentQuickLaunchTemplateURL(entity map[string]any, deliveryOptionID string) (string, error) {
	opt, err := quickLaunchDeliveryOption(entity, deliveryOptionID)
	if err != nil {
		return "", err
	}
	for _, raw := range asSlice(opt["DeploymentTemplates"]) {
		if tpl, ok := raw.(map[string]any); ok {
			if u, _ := tpl["TemplateUrl"].(string); u != "" {
				return u, nil
			}
		}
	}
	return "", nil
}

func DeliveryURLsMatch(entity map[string]any, deliveryOptionID string, urls DeliveryURLs) (bool, error) {
	opt, err := quickLaunchDeliveryOption(entity, deliveryOptionID)
	if err != nil {
		return false, err
	}
	fulfillment, _ := opt["FulfillmentUrl"].(string)
	launch, _ := opt["LaunchUrl"].(string)
	if fulfillment != urls.FulfillmentURL || launch != urls.LaunchURL {
		return false, nil
	}
	for _, other := range saasURLDeliveryOptions(entity) {
		if current, _ := other["FulfillmentUrl"].(string); current != urls.FulfillmentURL {
			return false, nil
		}
	}
	return true, nil
}

type DeliveryOption struct {
	ID             string
	Title          string
	Visibility     string
	FulfillmentURL string
	LaunchURL      string
	TemplateURL    string
}

func SaaSDeliveryOptions(entity map[string]any) []DeliveryOption {
	var out []DeliveryOption
	for _, rawVersion := range asSlice(entity["Versions"]) {
		version, ok := rawVersion.(map[string]any)
		if !ok {
			continue
		}
		for _, rawOpt := range asSlice(version["DeliveryOptions"]) {
			opt, ok := rawOpt.(map[string]any)
			if !ok {
				continue
			}
			if _, ok := opt["FulfillmentUrl"]; !ok && len(asSlice(opt["DeploymentTemplates"])) == 0 {
				continue
			}
			o := DeliveryOption{}
			o.ID, _ = opt["Id"].(string)
			o.Title, _ = opt["Title"].(string)
			o.Visibility, _ = opt["Visibility"].(string)
			o.FulfillmentURL, _ = opt["FulfillmentUrl"].(string)
			o.LaunchURL, _ = opt["LaunchUrl"].(string)
			for _, rawTpl := range asSlice(opt["DeploymentTemplates"]) {
				if tpl, ok := rawTpl.(map[string]any); ok {
					if o.TemplateURL == "" {
						o.TemplateURL, _ = tpl["TemplateUrl"].(string)
					}
					if o.Title == "" {
						o.Title, _ = tpl["Title"].(string)
					}
				}
			}
			out = append(out, o)
		}
	}
	return out
}

func saasURLDeliveryOptions(entity map[string]any) []map[string]any {
	var out []map[string]any
	for _, rawVersion := range asSlice(entity["Versions"]) {
		version, ok := rawVersion.(map[string]any)
		if !ok {
			continue
		}
		for _, rawOpt := range asSlice(version["DeliveryOptions"]) {
			opt, ok := rawOpt.(map[string]any)
			if !ok || len(asSlice(opt["DeploymentTemplates"])) > 0 {
				continue
			}
			if _, ok := opt["FulfillmentUrl"]; ok {
				out = append(out, opt)
			}
		}
	}
	return out
}

func quickLaunchDeliveryOption(entity map[string]any, deliveryOptionID string) (map[string]any, error) {
	var matches []map[string]any
	for _, rawVersion := range asSlice(entity["Versions"]) {
		version, ok := rawVersion.(map[string]any)
		if !ok {
			continue
		}
		for _, rawOpt := range asSlice(version["DeliveryOptions"]) {
			opt, ok := rawOpt.(map[string]any)
			if !ok || len(asSlice(opt["DeploymentTemplates"])) == 0 {
				continue
			}
			if deliveryOptionID == "" || opt["Id"] == deliveryOptionID {
				matches = append(matches, opt)
			}
		}
	}
	switch {
	case len(matches) == 1:
		return matches[0], nil
	case len(matches) == 0 && deliveryOptionID != "":
		return nil, fmt.Errorf("delivery option %s with a deployment template was not found", deliveryOptionID)
	case len(matches) == 0:
		return nil, fmt.Errorf("the product has no delivery option with a deployment template; enable Quick Launch first")
	default:
		return nil, fmt.Errorf("the product has %d delivery options with deployment templates; set delivery_option_id", len(matches))
	}
}

func asSlice(v any) []any {
	s, _ := v.([]any)
	return s
}

func marketplaceImageTag(img string) string {
	name := img[strings.LastIndex(img, "/")+1:]
	if strings.Contains(name, "@") {
		return ""
	}
	_, tag, _ := strings.Cut(name, ":")
	return tag
}

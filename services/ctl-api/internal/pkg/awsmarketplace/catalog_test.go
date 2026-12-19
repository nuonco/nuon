package awsmarketplace

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const saasEntityFixture = `{
  "Versions": [{
    "Id": "version-abc",
    "DeliveryOptions": [
      {"Id": "do-plain", "Type": "SoftwareRegistration", "FulfillmentUrl": "https://example.com/"},
      {
        "Id": "do-quicklaunch",
        "Type": "SoftwareRegistration",
        "FulfillmentUrl": "https://example.com/fulfill",
        "LaunchUrl": "https://example.com/launch",
        "UsageInstructions": "Subscribe, then launch.",
        "Visibility": "Limited",
        "QuickLaunchEnabled": true,
        "DeploymentTemplates": [{
          "Type": "CloudFormation@1.0",
          "Title": "Acme install",
          "Description": "One install.",
          "IamPolicy": "{\"Version\":\"2012-10-17\"}",
          "TemplateUrl": "https://awsmp-cft.s3.us-east-1.amazonaws.com/old/template.json",
          "DefaultStackName": "nuon-install"
        }]
      }
    ]
  }]
}`

func entityFixture(t *testing.T) map[string]any {
	var entity map[string]any
	require.NoError(t, json.Unmarshal([]byte(saasEntityFixture), &entity))
	return entity
}

func TestQuickLaunchTemplateChange(t *testing.T) {
	entity := entityFixture(t)
	newURL := "https://acme-pkg.s3.us-east-1.amazonaws.com/pkg/abc/template.json"

	change, id, err := QuickLaunchTemplateChange("prod-acme", "", &DeploymentTemplate{Title: "Acme 2026-12-16", TemplateURL: newURL}, DeliveryURLs{}, entity)
	require.NoError(t, err)
	assert.Equal(t, "do-quicklaunch", id)
	assert.Equal(t, "UpdateDeliveryOptions", change.ChangeType)
	assert.Equal(t, "SaaSProduct@1.0", change.EntityType)

	raw, err := json.Marshal(change.Details)
	require.NoError(t, err)
	var got struct {
		DeliveryOptions []struct {
			ID      string `json:"Id"`
			Details struct {
				SaaS struct {
					LaunchURL           string `json:"LaunchUrl"`
					FulfillmentURL      string `json:"FulfillmentUrl"`
					UsageInstructions   string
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
	require.NoError(t, json.Unmarshal(raw, &got))
	require.Len(t, got.DeliveryOptions, 1)
	opt := got.DeliveryOptions[0]
	assert.Equal(t, "do-quicklaunch", opt.ID)
	assert.Equal(t, "https://example.com/launch", opt.Details.SaaS.LaunchURL)
	assert.Equal(t, "https://example.com/fulfill", opt.Details.SaaS.FulfillmentURL)
	assert.Equal(t, "Subscribe, then launch.", opt.Details.SaaS.UsageInstructions)
	require.Len(t, opt.Details.SaaS.DeploymentTemplates, 2)
	tpl := opt.Details.SaaS.DeploymentTemplates[0]
	assert.Equal(t, newURL, tpl.CloudFormationDetails.TemplateURL)
	assert.Equal(t, "nuon-install", tpl.CloudFormationDetails.DefaultStackName)
	assert.Equal(t, "Acme 2026-12-16", tpl.Title)
	assert.Equal(t, quickLaunchPolicy, tpl.IamPolicy)
	kept := opt.Details.SaaS.DeploymentTemplates[1]
	assert.Equal(t, "Acme install", kept.Title)
	assert.Contains(t, kept.CloudFormationDetails.TemplateURL, "/old/template.json")
	assert.Equal(t, "nuon-install", kept.CloudFormationDetails.DefaultStackName)
	assert.NotContains(t, string(raw), "Visibility")
	assert.NotContains(t, string(raw), "QuickLaunchEnabled")

	current, err := CurrentQuickLaunchTemplateURL(entity, "")
	require.NoError(t, err)
	assert.Contains(t, current, "/old/template.json")
}

func TestQuickLaunchTemplateChangeDeliveryURLs(t *testing.T) {
	entity := entityFixture(t)
	urls := PlaneDeliveryURLs("https://api.acme.example.com/")
	assert.Equal(t, DeliveryURLs{
		FulfillmentURL: "https://api.acme.example.com/v1/aws-marketplace/fulfillment",
		LaunchURL:      "https://api.acme.example.com/v1/aws-marketplace/launch",
	}, urls)

	match, err := DeliveryURLsMatch(entity, "", urls)
	require.NoError(t, err)
	assert.False(t, match)

	change, _, err := QuickLaunchTemplateChange("prod-acme", "", nil, urls, entity)
	require.NoError(t, err)
	raw, err := json.Marshal(change.Details)
	require.NoError(t, err)
	var got struct {
		DeliveryOptions []struct {
			ID      string `json:"Id"`
			Details struct {
				SaaS map[string]any `json:"SaaSUrlDeliveryOptionDetails"`
			}
		}
	}
	require.NoError(t, json.Unmarshal(raw, &got))
	require.Len(t, got.DeliveryOptions, 1)
	quick := got.DeliveryOptions[0]
	assert.Equal(t, "do-quicklaunch", quick.ID)
	assert.Equal(t, urls.FulfillmentURL, quick.Details.SaaS["FulfillmentUrl"])
	assert.Equal(t, urls.LaunchURL, quick.Details.SaaS["LaunchUrl"])
	assert.Equal(t, "Subscribe, then launch.", quick.Details.SaaS["UsageInstructions"])
	require.Len(t, quick.Details.SaaS["DeploymentTemplates"], 1)

	plain, ok := FulfillmentURLChange("prod-acme", entity, urls)
	require.True(t, ok)
	options := plain.Details.(map[string]any)["DeliveryOptions"].([]any)
	require.Len(t, options, 1)
	assert.Equal(t, map[string]any{
		"Id":      "do-plain",
		"Details": map[string]any{"SaaSUrlDeliveryOptionDetails": map[string]any{"FulfillmentUrl": urls.FulfillmentURL}},
	}, options[0])
}

func TestDeliveryURLsMatch(t *testing.T) {
	urls := PlaneDeliveryURLs("https://api.acme.example.com")
	set := func(entity map[string]any, id, key, value string) {
		for _, o := range entity["Versions"].([]any)[0].(map[string]any)["DeliveryOptions"].([]any) {
			if opt := o.(map[string]any); opt["Id"] == id {
				opt[key] = value
			}
		}
	}

	entity := entityFixture(t)
	set(entity, "do-quicklaunch", "FulfillmentUrl", urls.FulfillmentURL)
	set(entity, "do-quicklaunch", "LaunchUrl", urls.LaunchURL)
	set(entity, "do-plain", "FulfillmentUrl", urls.FulfillmentURL)
	match, err := DeliveryURLsMatch(entity, "", urls)
	require.NoError(t, err)
	assert.True(t, match)

	_, ok := FulfillmentURLChange("prod-acme", entity, urls)
	assert.False(t, ok)

	set(entity, "do-plain", "FulfillmentUrl", "https://api.other.example.com/v1/aws-marketplace/fulfillment")
	match, err = DeliveryURLsMatch(entity, "", urls)
	require.NoError(t, err)
	assert.False(t, match)
}

func TestFulfillmentURLChangeKeepsLaunchURLAndUsage(t *testing.T) {
	urls := PlaneDeliveryURLs("https://api.acme.example.com")
	entity := map[string]any{"Versions": []any{map[string]any{"DeliveryOptions": []any{map[string]any{
		"Id":                "do-plain",
		"FulfillmentUrl":    "https://api.other.example.com/v1/aws-marketplace/fulfillment",
		"LaunchUrl":         "https://api.other.example.com/v1/aws-marketplace/launch",
		"UsageInstructions": "Set up your account first.",
	}}}}}

	change, ok := FulfillmentURLChange("prod-acme", entity, urls)
	require.True(t, ok)
	options := change.Details.(map[string]any)["DeliveryOptions"].([]any)
	assert.Equal(t, map[string]any{
		"FulfillmentUrl":    urls.FulfillmentURL,
		"LaunchUrl":         urls.LaunchURL,
		"UsageInstructions": "Set up your account first.",
	}, options[0].(map[string]any)["Details"].(map[string]any)["SaaSUrlDeliveryOptionDetails"])
}

func TestQuickLaunchTemplateChangeErrors(t *testing.T) {
	entity := entityFixture(t)
	_, _, err := QuickLaunchTemplateChange("prod-acme", "do-missing", &DeploymentTemplate{TemplateURL: "https://x"}, DeliveryURLs{}, entity)
	assert.ErrorContains(t, err, "do-missing")

	_, _, err = QuickLaunchTemplateChange("prod-acme", "", nil, DeliveryURLs{}, map[string]any{})
	assert.ErrorContains(t, err, "enable Quick Launch")

	_, err = DeliveryURLsMatch(map[string]any{}, "", DeliveryURLs{})
	assert.ErrorContains(t, err, "enable Quick Launch")
}

func TestContainerVersionChange(t *testing.T) {
	img := "709825985650.dkr.ecr.us-east-1.amazonaws.com/acme/runner:1.2.0"
	change, err := ContainerVersionChange("prod-addon", ContainerVersion{Version: "1.2.0", Images: []string{img}})
	require.NoError(t, err)
	assert.Equal(t, "AddDeliveryOptions", change.ChangeType)
	assert.Equal(t, "ContainerProduct@1.0", change.EntityType)
	raw, err := json.Marshal(change.Details)
	require.NoError(t, err)
	assert.Contains(t, string(raw), `"VersionTitle":"1.2.0"`)
	assert.Contains(t, string(raw), img)
	assert.Contains(t, string(raw), `"CompatibleServices":["ECS","EKS"]`)

	_, err = ContainerVersionChange("prod-addon", ContainerVersion{Version: "1.2.0", Images: []string{"123456789012.dkr.ecr.us-east-1.amazonaws.com/acme/runner:1.2.0"}})
	assert.ErrorContains(t, err, "not in the AWS Marketplace registry")
	for _, bad := range []string{"acme/runner", "acme/runner:latest", "acme/runner:LATEST", "acme/runner@sha256:" + strings.Repeat("a", 64)} {
		_, err = ContainerVersionChange("prod-addon", ContainerVersion{Version: "1.2.0", Images: []string{"709825985650.dkr.ecr.us-east-1.amazonaws.com/" + bad}})
		assert.ErrorContains(t, err, "needs a version tag", bad)
	}
	_, err = ContainerVersionChange("prod-addon", ContainerVersion{Version: "", Images: []string{img}})
	assert.Error(t, err)
	_, err = ContainerVersionChange("", ContainerVersion{Version: "1", Images: []string{img}})
	assert.Error(t, err)
}

func TestChangeRequestToken(t *testing.T) {
	change := func(url string) Change {
		return Change{ChangeType: "UpdateDeliveryOptions", EntityType: saasProductEntityType, EntityID: "prod-acme", Details: map[string]any{"FulfillmentUrl": url}}
	}
	a := ChangeRequestToken("nuon-tpl-", "2026-01-01T00:00:00Z", change("https://a.example.com"))
	assert.Len(t, a, 36)
	assert.True(t, strings.HasPrefix(a, "nuon-tpl-"))
	assert.Equal(t, a, ChangeRequestToken("nuon-tpl-", "2026-01-01T00:00:00Z", change("https://a.example.com")))
	assert.NotEqual(t, a, ChangeRequestToken("nuon-tpl-", "2026-01-02T00:00:00Z", change("https://a.example.com")))
	assert.NotEqual(t, a, ChangeRequestToken("nuon-tpl-", "2026-01-01T00:00:00Z", change("https://b.example.com")))
}

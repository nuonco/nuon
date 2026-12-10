package awsmarketplace

import (
	"encoding/json"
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

	change, id, err := QuickLaunchTemplateChange("prod-acme", "", newURL, entity)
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
	require.Len(t, opt.Details.SaaS.DeploymentTemplates, 1)
	tpl := opt.Details.SaaS.DeploymentTemplates[0]
	assert.Equal(t, newURL, tpl.CloudFormationDetails.TemplateURL)
	assert.Equal(t, "nuon-install", tpl.CloudFormationDetails.DefaultStackName)
	assert.Equal(t, "Acme install", tpl.Title)
	assert.Equal(t, `{"Version":"2012-10-17"}`, tpl.IamPolicy)
	assert.NotContains(t, string(raw), "Visibility")
	assert.NotContains(t, string(raw), "QuickLaunchEnabled")

	current, err := CurrentQuickLaunchTemplateURL(entity, "")
	require.NoError(t, err)
	assert.Contains(t, current, "/old/template.json")
}

func TestQuickLaunchTemplateChangeErrors(t *testing.T) {
	entity := entityFixture(t)
	_, _, err := QuickLaunchTemplateChange("prod-acme", "do-missing", "https://x", entity)
	assert.ErrorContains(t, err, "do-missing")

	_, _, err = QuickLaunchTemplateChange("prod-acme", "", "https://x", map[string]any{})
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
	_, err = ContainerVersionChange("prod-addon", ContainerVersion{Version: "", Images: []string{img}})
	assert.Error(t, err)
	_, err = ContainerVersionChange("", ContainerVersion{Version: "1", Images: []string{img}})
	assert.Error(t, err)
}

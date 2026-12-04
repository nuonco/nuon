package cloudformation

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	testMarketplaceInstallID = "mpinstall0000000000000000a"
	testMarketplaceSecretARN = "mpphsecretarn0000000000000"
)

var testMarketplaceIdentities = []MarketplaceIdentity{
	{Sentinel: testMarketplaceInstallID, SecretKey: "InstallId"},
	{Sentinel: testMarketplaceSecretARN, SecretKey: "PhoneHomeSecretArn"},
}

func marketplaceTestTemplate() string {
	return `{
  "Resources": {
    "PhoneHomeRole": {
      "Type": "AWS::IAM::Role",
      "Properties": {
        "RoleName": "` + testMarketplaceInstallID + `-phone-home",
        "Policies": [{
          "PolicyName": "PhoneHomeSecretPolicy",
          "PolicyDocument": {"Statement": [{"Effect": "Allow", "Action": "secretsmanager:GetSecretValue", "Resource": "` + testMarketplaceSecretARN + `"}]}
        }]
      }
    },
    "PhoneHomeFunction": {
      "Type": "AWS::Lambda::Function",
      "Properties": {
        "Environment": {"Variables": {
          "NUON_PHONE_HOME_SECRET_ARN": "` + testMarketplaceSecretARN + `",
          "NUON_PHONE_HOME_SECRET_REGION": "us-west-2"
        }}
      }
    }
  }
}`
}

func TestToMarketplaceTemplate_ReadsIdentitiesFromDeploymentSecret(t *testing.T) {
	out, err := ToMarketplaceTemplate([]byte(marketplaceTestTemplate()), testMarketplaceIdentities)
	require.NoError(t, err)

	for _, sentinel := range []string{testMarketplaceInstallID, testMarketplaceSecretARN} {
		assert.NotContains(t, string(out), sentinel)
	}

	var doc map[string]map[string]any
	require.NoError(t, json.Unmarshal(out, &doc))
	require.Contains(t, doc["Parameters"], "NuonDeploymentParameters")

	str := string(out)
	assert.Contains(t, str, "{{resolve:secretsmanager:${NuonDeploymentParameters}:SecretString:InstallId}}")
	assert.Contains(t, str, "{{resolve:secretsmanager:${NuonDeploymentParameters}:SecretString:PhoneHomeSecretArn}}")
	assert.Equal(t, 2, strings.Count(str, ":SecretString:PhoneHomeSecretArn}}"),
		"role policy resource and function env var should both read the phone-home secret ARN")
}

func TestToMarketplaceTemplate_BoundsEveryRole(t *testing.T) {
	out, err := ToMarketplaceTemplate([]byte(marketplaceTestTemplate()), testMarketplaceIdentities)
	require.NoError(t, err)

	var doc struct {
		Resources map[string]struct {
			Type       string
			Properties map[string]any
		}
	}
	require.NoError(t, json.Unmarshal(out, &doc))
	require.Contains(t, doc.Resources, "WorkloadPermissionBoundary")
	assert.Equal(t, map[string]any{"Ref": "WorkloadPermissionBoundary"}, doc.Resources["PhoneHomeRole"].Properties["PermissionsBoundary"])
}

func TestToMarketplaceTemplate_RejectsIdentityInOutputs(t *testing.T) {
	tmpl := `{"Resources": {}, "Outputs": {"Id": {"Value": "` + testMarketplaceInstallID + `"}}}`
	_, err := ToMarketplaceTemplate([]byte(tmpl), testMarketplaceIdentities)
	require.Error(t, err)
}

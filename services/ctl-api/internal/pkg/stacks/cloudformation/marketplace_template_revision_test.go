package cloudformation

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestMarketplaceTemplateReportsRevision(t *testing.T) {
	const installSentinel = "mpinstall0000000000000000a"
	raw, err := json.Marshal(map[string]any{
		"AWSTemplateFormatVersion": "2010-09-09",
		"Resources": map[string]any{
			"PhoneHomeFunction": phoneHomeFixture(installSentinel),
			"PhoneHomeProps": map[string]any{
				"Type": "Custom::PhoneHomeProps",
				"Properties": map[string]any{
					"ServiceToken": map[string]any{"Fn::GetAtt": []any{"PhoneHomeFunction", "Arn"}},
					"region":       map[string]any{"Ref": "AWS::Region"},
				},
			},
		},
	})
	require.NoError(t, err)
	identities := []MarketplaceIdentity{{Sentinel: installSentinel, SecretKey: "install_id"}}

	props := func(t *testing.T, pkg *MarketplacePackage) map[string]any {
		out, err := ToMarketplaceTemplate(raw, identities, pkg)
		require.NoError(t, err)
		var got map[string]any
		require.NoError(t, json.Unmarshal(out, &got))
		return got["Resources"].(map[string]any)["PhoneHomeProps"].(map[string]any)["Properties"].(map[string]any)
	}

	withPackage := props(t, &MarketplacePackage{S3BucketName: "acme-pkg", S3BucketRegion: "us-east-1", S3KeyPrefix: "pkg/0123456789abcdef/"})
	require.Equal(t, map[string]any{"Ref": "MPS3KeyPrefix"}, withPackage[MarketplaceTemplateKeyPrefixProp])
	require.Equal(t, map[string]any{"Ref": "AWS::StackId"}, withPackage[MarketplaceStackIDProp])

	withoutPackage := props(t, nil)
	require.NotContains(t, withoutPackage, MarketplaceTemplateKeyPrefixProp)
	require.Equal(t, map[string]any{"Ref": "AWS::StackId"}, withoutPackage[MarketplaceStackIDProp])
}

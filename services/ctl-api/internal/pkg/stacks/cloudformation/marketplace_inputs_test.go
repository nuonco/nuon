package cloudformation

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	pkgappbundle "github.com/nuonco/nuon/pkg/appbundle"
)

func TestMarketplaceInputPlaceholderRewriteAndNestedDetection(t *testing.T) {
	const installSentinel = "mpinstall0000000000000000a"
	domainSentinel := pkgappbundle.InputPlaceholder("root_domain")
	workspaceSentinel := pkgappbundle.InputPlaceholder("workspace-id")
	kmsSentinel := pkgappbundle.InputPlaceholder("kms_identity_unique_id")

	tpl := map[string]any{
		"AWSTemplateFormatVersion": "2010-09-09",
		"Resources": map[string]any{
			"PhoneHomeFunction": phoneHomeFixture(installSentinel),
			"DnsZoneStack": map[string]any{
				"Type": "AWS::CloudFormation::Stack",
				"Properties": map[string]any{
					"TemplateURL": "https://s3.amazonaws.com/bucket/dns.yaml",
					"Parameters": map[string]any{
						"RootDomain":  domainSentinel,
						"StaticParam": "unchanged",
					},
					"Tags": []any{
						map[string]any{"Key": "workspace-id", "Value": workspaceSentinel},
						map[string]any{"Key": "static", "Value": "keep"},
					},
				},
			},
			"CustomerKmsKey": map[string]any{
				"Type": "AWS::CloudFormation::Stack",
				"Properties": map[string]any{
					"TemplateURL": "https://s3.amazonaws.com/bucket/kms.yaml",
					"Parameters": map[string]any{
						"IdentityUniqueId": kmsSentinel,
					},
				},
			},
			"TaggedBucket": map[string]any{
				"Type": "AWS::S3::Bucket",
				"Properties": map[string]any{
					"BucketName": "acme-" + installSentinel + "-data",
					"Tags": []any{
						map[string]any{"Key": "workspace-id", "Value": workspaceSentinel},
					},
				},
			},
		},
	}

	raw, err := json.Marshal(tpl)
	require.NoError(t, err)

	identities := []MarketplaceIdentity{
		{Sentinel: installSentinel, SecretKey: "install_id"},
		{Sentinel: domainSentinel, SecretKey: MarketplaceInputSecretKey("root_domain")},
		{Sentinel: workspaceSentinel, SecretKey: MarketplaceInputSecretKey("workspace-id")},
		{Sentinel: kmsSentinel, SecretKey: MarketplaceInputSecretKey("kms_identity_unique_id")},
	}

	out, err := ToMarketplaceTemplate(raw, identities, nil)
	require.NoError(t, err)
	require.NotContains(t, string(out), pkgappbundle.InputPlaceholderPrefix)
	require.Contains(t, string(out), ":SecretString:input_root_domain}}")
	require.Contains(t, string(out), ":SecretString:input_workspace-id}}")
	require.Contains(t, string(out), "MarketplaceInputWorkspaceId")
	require.NotContains(t, string(out), "MarketplaceInputWorkspace-id")

	secretParams, err := NestedStackSecretParameters(out)
	require.NoError(t, err)
	require.Equal(t, []string{"RootDomain"}, secretParams["DnsZoneStack"])
	require.Equal(t, []string{"IdentityUniqueId"}, secretParams["CustomerKmsKey"])
}

func TestRejectsSecretInputInRootConditionsAndOutputs(t *testing.T) {
	const installSentinel = "mpinstall0000000000000000a"
	inputSentinel := pkgappbundle.InputPlaceholder("kms_identity_unique_id")
	identities := []MarketplaceIdentity{
		{Sentinel: installSentinel, SecretKey: "install_id"},
		{Sentinel: inputSentinel, SecretKey: MarketplaceInputSecretKey("kms_identity_unique_id")},
	}

	withCondition, err := json.Marshal(map[string]any{
		"AWSTemplateFormatVersion": "2010-09-09",
		"Conditions": map[string]any{
			"HasKms": map[string]any{"Fn::Not": []any{map[string]any{"Fn::Equals": []any{inputSentinel, ""}}}},
		},
		"Resources": map[string]any{
			"PhoneHomeFunction": phoneHomeFixture(installSentinel),
		},
	})
	require.NoError(t, err)
	_, err = ToMarketplaceTemplate(withCondition, identities, nil)
	require.ErrorContains(t, err, "Conditions reference an install identity")

	withOutput, err := json.Marshal(map[string]any{
		"AWSTemplateFormatVersion": "2010-09-09",
		"Resources": map[string]any{
			"PhoneHomeFunction": phoneHomeFixture(installSentinel),
		},
		"Outputs": map[string]any{
			"Domain": map[string]any{"Value": inputSentinel},
		},
	})
	require.NoError(t, err)
	_, err = ToMarketplaceTemplate(withOutput, identities, nil)
	require.ErrorContains(t, err, "Outputs reference an install identity")
}

func TestValidateNestedTemplateSecretParams(t *testing.T) {
	kmsWithCondition := []byte(`AWSTemplateFormatVersion: "2010-09-09"
Parameters:
  IdentityUniqueId:
    Type: String
Conditions:
  Enabled: !Not [!Equals [!Ref IdentityUniqueId, ""]]
Resources:
  Key:
    Type: AWS::KMS::Key
    Condition: Enabled
`)
	err := ValidateNestedTemplateSecretParams("custom-kms.yaml", kmsWithCondition, []string{"IdentityUniqueId"})
	require.ErrorContains(t, err, `nested template "custom-kms.yaml" Conditions references secret-backed parameter "IdentityUniqueId"`)

	dnsWithOutput := []byte(`AWSTemplateFormatVersion: "2010-09-09"
Parameters:
  RootDomain:
    Type: String
Resources:
  Zone:
    Type: AWS::Route53::HostedZone
    Properties:
      Name: !Ref RootDomain
Outputs:
  DomainEcho:
    Value: !Sub "${RootDomain}"
`)
	err = ValidateNestedTemplateSecretParams("custom-dns.yaml", dnsWithOutput, []string{"RootDomain"})
	require.ErrorContains(t, err, `nested template "custom-dns.yaml" Outputs references secret-backed parameter "RootDomain"`)

	validResourceOnly := []byte(`AWSTemplateFormatVersion: "2010-09-09"
Parameters:
  RootDomain:
    Type: String
Resources:
  Zone:
    Type: AWS::Route53::HostedZone
    Properties:
      Name: !Sub "app.${RootDomain}."
Outputs:
  HostedZoneId:
    Value: !Ref Zone
`)
	require.NoError(t, ValidateNestedTemplateSecretParams("custom-dns.yaml", validResourceOnly, []string{"RootDomain"}))
}

func TestNestedSensitiveParametersRequireNoEcho(t *testing.T) {
	root, err := json.Marshal(map[string]any{
		"Resources": map[string]any{
			"Db": map[string]any{
				"Type": "AWS::CloudFormation::Stack",
				"Properties": map[string]any{
					"Parameters": map[string]any{
						"Password":  map[string]any{"Fn::Sub": "{{resolve:secretsmanager:${MarketplaceSecretArn}:SecretString:input_db_password}}"},
						"InstallId": map[string]any{"Fn::Sub": "{{resolve:secretsmanager:${MarketplaceSecretArn}:SecretString:install_id}}"},
						"Name":      map[string]any{"Fn::Sub": "{{resolve:secretsmanager:${MarketplaceSecretArn}:SecretString:input_db_password_name}}"},
					},
				},
			},
		},
	})
	require.NoError(t, err)

	sensitive, err := NestedStackSensitiveParameters(root, []string{"input_db_password"})
	require.NoError(t, err)
	require.Equal(t, map[string][]string{"Db": {"Password"}}, sensitive)

	missing := []byte(`
Parameters:
  Password:
    Type: String
`)
	require.ErrorContains(t, ValidateNestedTemplateNoEcho("db.yaml", missing, sensitive["Db"]), "NoEcho")

	set := []byte(`{"Parameters": {"Password": {"Type": "String", "NoEcho": true}}}`)
	require.NoError(t, ValidateNestedTemplateNoEcho("db.json", set, sensitive["Db"]))
}

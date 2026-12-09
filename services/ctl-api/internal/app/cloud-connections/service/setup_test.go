package service

import (
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	cloudconnections "github.com/nuonco/nuon/services/ctl-api/internal/app/cloud-connections"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/oidcissuer"
)

func TestAWSSetup(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	issuer, err := oidcissuer.New("https://api.example.com", key, "example-key")
	require.NoError(t, err)
	svc := &service{issuer: issuer, jwks: issuer.PublicJWKS()}

	tests := map[string]struct {
		preset  app.CloudConnectionPreset
		want    []string
		notWant []string
	}{
		"stacks": {
			preset:  app.CloudConnectionPresetStacks,
			want:    []string{"cloudformation:CreateStack", "cloudformation:DescribeStacks", "iam:CreatePolicy", "iam:GetInstanceProfile", "iam:CreateServiceLinkedRole", "secretsmanager:CreateSecret"},
			notWant: []string{"ecr:"},
		},
		"custom trust only": {
			preset:  app.CloudConnectionPresetCustom,
			want:    []string{"sts:AssumeRoleWithWebIdentity", "api.example.com:sub", "org:org_example:connection:cc_example"},
			notWant: []string{"cloudformation:", "ecr:", "put-role-policy", "aws_iam_role_policy", "Policies:"},
		},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			connection := &app.CloudConnection{ID: "cc_example", OrgID: "org_example", Platform: app.CloudPlatformAWS, TargetID: "123456789012", DefaultRegion: "us-east-1", Preset: test.preset}
			got := svc.setup(connection)
			policy, err := json.Marshal(got.PermissionsPolicy)
			require.NoError(t, err)
			if test.preset == app.CloudConnectionPresetStacks {
				assert.Contains(t, string(policy), "cloudformation:DescribeStacks")
				assert.Contains(t, string(policy), "cloudformation:ListStacks")
				assert.Contains(t, string(policy), "ec2:RunInstances")
				assert.Contains(t, string(policy), "ssm:GetParameters")
				for _, action := range []string{
					"autoscaling:DescribeLifecycleHooks", "autoscaling:DescribeNotificationConfigurations", "iam:GetAccountSummary", "iam:ListPoliciesGrantingServiceAccess", "lambda:GetAccountSettings", "servicequotas:GetServiceQuota",
					"autoscaling:CreateOrUpdateTags", "autoscaling:DeleteTags", "autoscaling:DescribeAutoScalingInstances", "autoscaling:DescribeTags", "autoscaling:ResumeProcesses", "autoscaling:SetDesiredCapacity", "autoscaling:SuspendProcesses", "autoscaling:TerminateInstanceInAutoScalingGroup",
					"cloudformation:DescribeStackResource",
					"ec2:CreateLaunchTemplateVersion", "ec2:DeleteTags", "ec2:ReplaceRoute", "ec2:ReplaceRouteTableAssociation", "ec2:UpdateSecurityGroupRuleDescriptionsEgress", "ec2:UpdateSecurityGroupRuleDescriptionsIngress",
					"iam:CreatePolicyVersion", "iam:DeletePolicyVersion", "iam:DeleteRolePermissionsBoundary", "iam:ListEntitiesForPolicy", "iam:PutRolePermissionsBoundary", "iam:UpdateRole", "iam:UpdateRoleDescription",
					"lambda:GetFunctionCodeSigningConfig", "lambda:GetFunctionRecursionConfig", "lambda:GetFunctionScalingConfig", "lambda:GetRuntimeManagementConfig", "lambda:InvokeFunction",
					"logs:DeleteRetentionPolicy", "logs:DescribeIndexPolicies", "logs:DescribeResourcePolicies", "logs:GetDataProtectionPolicy", "logs:ListTagsForResource",
				} {
					assert.Contains(t, string(policy), action)
				}
			} else {
				assert.Nil(t, got.PermissionsPolicy)
			}
			material := string(policy) + got.CLI + got.Terraform + got.CloudFormation
			for _, value := range test.want {
				assert.Contains(t, material, value)
			}
			for _, value := range test.notWant {
				assert.NotContains(t, material, value)
			}
			assert.NotContains(t, got.CLI, "thumbprint")
		})
	}
}

func TestAWSMarketplaceSellerSetup(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	issuer, err := oidcissuer.New("https://api.example.com", key, "example-key")
	require.NoError(t, err)
	svc := &service{issuer: issuer, jwks: issuer.PublicJWKS()}
	connection := &app.CloudConnection{
		ID: "ccexample0000000000000000a", OrgID: "org_example", Platform: app.CloudPlatformAWS, TargetID: "123456789012",
		Principal: "arn:aws:iam::123456789012:role/nuon-marketplace-seller", DefaultRegion: "us-east-1",
		Preset: app.CloudConnectionPresetAWSMarketplaceSeller,
	}

	for _, existing := range []bool{false, true} {
		got := svc.setupWithPrincipal(connection, existing)
		policy, err := json.Marshal(got.PermissionsPolicy)
		require.NoError(t, err)
		for _, action := range []string{
			"aws-marketplace:StartChangeSet", "aws-marketplace:DescribeAgreement", "aws-marketplace:PutDeploymentParameter",
			"aws-marketplace:ResolveCustomer", "ecr:PutImage", "arn:aws:ecr:us-east-1:709825985650:repository/*",
			"arn:aws:s3:::nuon-marketplace-123456789012-ccexample0000000000000000a/pkg/*",
		} {
			assert.Contains(t, string(policy), action)
		}
		assert.NotContains(t, string(policy), "cloudformation:")
		assert.Contains(t, got.CLI, "put-role-policy")

		var template map[string]any
		require.NoError(t, json.Unmarshal([]byte(got.CloudFormation), &template))
		resources := template["Resources"].(map[string]any)
		for _, id := range []string{
			"NuonMarketplacePackageBucket", "NuonMarketplacePackageBucketPolicy", "NuonMarketplaceEventsConnection",
			"NuonMarketplaceEventsDestination", "NuonMarketplaceEventsRole", "NuonMarketplaceAgreementRule", "NuonConnectionPolicy",
		} {
			assert.Contains(t, resources, id)
		}
		assert.Equal(t, !existing, resources["NuonConnectionRole"] != nil)
		assert.Contains(t, template, "Rules")

		destination := resources["NuonMarketplaceEventsDestination"].(map[string]any)["Properties"].(map[string]any)
		assert.Equal(t, "https://api.example.com/v1/aws-marketplace/events/ccexample0000000000000000a", destination["InvocationEndpoint"])
		apiKey := resources["NuonMarketplaceEventsConnection"].(map[string]any)["Properties"].(map[string]any)["AuthParameters"].(map[string]any)["ApiKeyAuthParameters"].(map[string]any)
		assert.Equal(t, "X-Nuon-Marketplace-Token", apiKey["ApiKeyName"])
		assert.True(t, cloudconnections.VerifyMarketplaceEventsToken(issuer, connection.ID, apiKey["ApiKeyValue"].(string)))
		assert.False(t, cloudconnections.VerifyMarketplaceEventsToken(issuer, "ccother00000000000000000a", apiKey["ApiKeyValue"].(string)))

		pattern, err := json.Marshal(resources["NuonMarketplaceAgreementRule"].(map[string]any)["Properties"].(map[string]any)["EventPattern"])
		require.NoError(t, err)
		assert.JSONEq(t, `{"source":["aws.agreement-marketplace"],"detail-type":["Purchase Agreement Created - Proposer","Purchase Agreement Ended - Proposer"]}`, string(pattern))

		for _, value := range []string{"aws_cloudwatch_event_rule", "aws_cloudwatch_event_api_destination", "aws_s3_bucket_policy", "aws.agreement-marketplace"} {
			assert.Contains(t, got.Terraform, value)
		}
	}
}

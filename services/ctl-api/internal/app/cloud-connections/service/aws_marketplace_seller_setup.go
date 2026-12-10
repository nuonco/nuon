package service

import (
	"encoding/json"
	"fmt"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	cloudconnections "github.com/nuonco/nuon/services/ctl-api/internal/app/cloud-connections"
)

// AWS Marketplace hosts every seller's container images in this account's registry.
const marketplaceRegistryRepositories = "arn:aws:ecr:us-east-1:709825985650:repository/*"

func awsMarketplaceSellerPermissionsPolicy(connection *app.CloudConnection) map[string]any {
	bucket := cloudconnections.MarketplacePackageBucket(connection)
	return map[string]any{"Version": "2012-10-17", "Statement": []any{
		map[string]any{
			"Sid": "ManageMarketplaceListings", "Effect": "Allow",
			"Action": []string{
				"aws-marketplace:CancelChangeSet", "aws-marketplace:DescribeChangeSet", "aws-marketplace:DescribeEntity",
				"aws-marketplace:ListChangeSets", "aws-marketplace:ListEntities", "aws-marketplace:StartChangeSet",
			},
			"Resource": "*",
		},
		map[string]any{
			"Sid": "ReadMarketplaceAgreements", "Effect": "Allow",
			"Action":   []string{"aws-marketplace:DescribeAgreement", "aws-marketplace:GetAgreementTerms", "aws-marketplace:SearchAgreements"},
			"Resource": "*",
		},
		map[string]any{
			"Sid": "FulfillMarketplaceCustomers", "Effect": "Allow",
			"Action":   []string{"aws-marketplace:BatchMeterUsage", "aws-marketplace:PutDeploymentParameter", "aws-marketplace:ResolveCustomer"},
			"Resource": "*",
		},
		map[string]any{
			"Sid": "AuthorizeMarketplaceRegistry", "Effect": "Allow",
			"Action": []string{"ecr:GetAuthorizationToken"}, "Resource": "*",
		},
		map[string]any{
			"Sid": "PushMarketplaceImages", "Effect": "Allow",
			"Action": []string{
				"ecr:BatchCheckLayerAvailability", "ecr:BatchGetImage", "ecr:CompleteLayerUpload", "ecr:DescribeImages",
				"ecr:DescribeRepositories", "ecr:GetDownloadUrlForLayer", "ecr:InitiateLayerUpload", "ecr:PutImage", "ecr:UploadLayerPart",
			},
			"Resource": marketplaceRegistryRepositories,
		},
		map[string]any{
			"Sid": "PublishQuickLaunchTemplates", "Effect": "Allow",
			"Action":   []string{"s3:DeleteObject", "s3:GetObject", "s3:PutObject"},
			"Resource": "arn:aws:s3:::" + bucket + "/pkg/*",
		},
		map[string]any{
			"Sid": "ListQuickLaunchTemplates", "Effect": "Allow",
			"Action": []string{"s3:ListBucket"}, "Resource": "arn:aws:s3:::" + bucket,
		},
	}}
}

func marketplaceAgreementEventPattern() map[string]any {
	return map[string]any{
		"source":      []string{cloudconnections.MarketplaceAgreementEventSource},
		"detail-type": cloudconnections.MarketplaceAgreementEventTypes,
	}
}

func publicTemplatesPolicy(bucket string) map[string]any {
	return map[string]any{"Version": "2012-10-17", "Statement": []any{map[string]any{
		"Sid": "PublicQuickLaunchTemplates", "Effect": "Allow", "Principal": "*",
		"Action": "s3:GetObject", "Resource": "arn:aws:s3:::" + bucket + "/pkg/*",
	}}}
}

// addMarketplaceSellerSetup adds the package bucket and agreement event forwarding.
// Buyers' CloudFormation fetches nested Quick Launch templates anonymously, so objects
// under pkg/ are public; nothing else in the bucket is.
func (s *service) addMarketplaceSellerSetup(connection *app.CloudConnection, cloudFormation, resources map[string]any, response *SetupResponse) {
	bucket := cloudconnections.MarketplacePackageBucket(connection)
	name := "nuon-marketplace-" + connection.ID
	eventsURL := cloudconnections.MarketplaceEventsURL(s.issuer, connection)
	token := cloudconnections.MarketplaceEventsToken(s.issuer, connection)
	invokeTrust := map[string]any{"Version": "2012-10-17", "Statement": []any{map[string]any{
		"Effect": "Allow", "Principal": map[string]any{"Service": "events.amazonaws.com"}, "Action": "sts:AssumeRole",
	}}}

	cloudFormation["Rules"] = map[string]any{"MarketplaceSellerRegion": map[string]any{"Assertions": []any{map[string]any{
		"Assert":            map[string]any{"Fn::Equals": []any{map[string]any{"Ref": "AWS::Region"}, cloudconnections.MarketplaceSellerRegion}},
		"AssertDescription": "Deploy in us-east-1. AWS Marketplace only sends agreement events there.",
	}}}}
	resources["NuonMarketplacePackageBucket"] = map[string]any{"Type": "AWS::S3::Bucket", "Properties": map[string]any{
		"BucketName":        bucket,
		"OwnershipControls": map[string]any{"Rules": []any{map[string]any{"ObjectOwnership": "BucketOwnerEnforced"}}},
		"PublicAccessBlockConfiguration": map[string]any{
			"BlockPublicAcls": true, "IgnorePublicAcls": true, "BlockPublicPolicy": false, "RestrictPublicBuckets": false,
		},
		"BucketEncryption": map[string]any{"ServerSideEncryptionConfiguration": []any{map[string]any{
			"ServerSideEncryptionByDefault": map[string]any{"SSEAlgorithm": "AES256"},
		}}},
	}}
	resources["NuonMarketplacePackageBucketPolicy"] = map[string]any{"Type": "AWS::S3::BucketPolicy", "Properties": map[string]any{
		"Bucket": map[string]any{"Ref": "NuonMarketplacePackageBucket"}, "PolicyDocument": publicTemplatesPolicy(bucket),
	}}
	resources["NuonMarketplaceEventsConnection"] = map[string]any{"Type": "AWS::Events::Connection", "Properties": map[string]any{
		"Name": name, "AuthorizationType": "API_KEY",
		"AuthParameters": map[string]any{"ApiKeyAuthParameters": map[string]any{
			"ApiKeyName": cloudconnections.MarketplaceEventsTokenHeader, "ApiKeyValue": token,
		}},
	}}
	resources["NuonMarketplaceEventsDestination"] = map[string]any{"Type": "AWS::Events::ApiDestination", "Properties": map[string]any{
		"Name":                         name,
		"ConnectionArn":                map[string]any{"Fn::GetAtt": []string{"NuonMarketplaceEventsConnection", "Arn"}},
		"InvocationEndpoint":           eventsURL,
		"HttpMethod":                   "POST",
		"InvocationRateLimitPerSecond": 10,
	}}
	resources["NuonMarketplaceEventsRole"] = map[string]any{"Type": "AWS::IAM::Role", "Properties": map[string]any{
		"AssumeRolePolicyDocument": invokeTrust,
		"Policies": []any{map[string]any{"PolicyName": "invoke-api-destination", "PolicyDocument": map[string]any{
			"Version": "2012-10-17",
			"Statement": []any{map[string]any{
				"Effect": "Allow", "Action": "events:InvokeApiDestination",
				"Resource": map[string]any{"Fn::GetAtt": []string{"NuonMarketplaceEventsDestination", "Arn"}},
			}},
		}}},
	}}
	resources["NuonMarketplaceAgreementRule"] = map[string]any{"Type": "AWS::Events::Rule", "Properties": map[string]any{
		"Name": name, "EventPattern": marketplaceAgreementEventPattern(),
		"Targets": []any{map[string]any{
			"Id":          "nuon",
			"Arn":         map[string]any{"Fn::GetAtt": []string{"NuonMarketplaceEventsDestination", "Arn"}},
			"RoleArn":     map[string]any{"Fn::GetAtt": []string{"NuonMarketplaceEventsRole", "Arn"}},
			"RetryPolicy": map[string]any{"MaximumEventAgeInSeconds": 86400, "MaximumRetryAttempts": 185},
		}},
	}}

	bucketPolicyJSON, _ := json.MarshalIndent(publicTemplatesPolicy(bucket), "", "  ")
	patternJSON, _ := json.MarshalIndent(marketplaceAgreementEventPattern(), "", "  ")
	trustJSON, _ := json.MarshalIndent(invokeTrust, "", "  ")
	response.Terraform += fmt.Sprintf(`
# Apply in us-east-1: AWS Marketplace only sends agreement events there.
resource "aws_s3_bucket" "nuon_marketplace_packages" {
  bucket = %[1]q
}

resource "aws_s3_bucket_ownership_controls" "nuon_marketplace_packages" {
  bucket = aws_s3_bucket.nuon_marketplace_packages.id
  rule {
    object_ownership = "BucketOwnerEnforced"
  }
}

resource "aws_s3_bucket_public_access_block" "nuon_marketplace_packages" {
  bucket                  = aws_s3_bucket.nuon_marketplace_packages.id
  block_public_acls       = true
  ignore_public_acls      = true
  block_public_policy     = false
  restrict_public_buckets = false
}

resource "aws_s3_bucket_policy" "nuon_marketplace_packages" {
  bucket     = aws_s3_bucket.nuon_marketplace_packages.id
  policy     = jsonencode(%[2]s)
  depends_on = [aws_s3_bucket_public_access_block.nuon_marketplace_packages]
}

resource "aws_cloudwatch_event_connection" "nuon_marketplace" {
  name               = %[3]q
  authorization_type = "API_KEY"
  auth_parameters {
    api_key {
      key   = %[4]q
      value = %[5]q
    }
  }
}

resource "aws_cloudwatch_event_api_destination" "nuon_marketplace" {
  name                             = %[3]q
  connection_arn                   = aws_cloudwatch_event_connection.nuon_marketplace.arn
  invocation_endpoint              = %[6]q
  http_method                      = "POST"
  invocation_rate_limit_per_second = 10
}

resource "aws_iam_role" "nuon_marketplace_events" {
  name_prefix        = "nuon-marketplace-events-"
  assume_role_policy = jsonencode(%[7]s)
}

resource "aws_iam_role_policy" "nuon_marketplace_events" {
  name = "invoke-api-destination"
  role = aws_iam_role.nuon_marketplace_events.id
  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [{
      Effect   = "Allow"
      Action   = "events:InvokeApiDestination"
      Resource = aws_cloudwatch_event_api_destination.nuon_marketplace.arn
    }]
  })
}

resource "aws_cloudwatch_event_rule" "nuon_marketplace_agreements" {
  name          = %[3]q
  event_pattern = jsonencode(%[8]s)
}

resource "aws_cloudwatch_event_target" "nuon_marketplace_agreements" {
  rule      = aws_cloudwatch_event_rule.nuon_marketplace_agreements.name
  target_id = "nuon"
  arn       = aws_cloudwatch_event_api_destination.nuon_marketplace.arn
  role_arn  = aws_iam_role.nuon_marketplace_events.arn
  retry_policy {
    maximum_event_age_in_seconds = 86400
    maximum_retry_attempts       = 185
  }
}
`, bucket, bucketPolicyJSON, name, cloudconnections.MarketplaceEventsTokenHeader, token, eventsURL, trustJSON, patternJSON)
}

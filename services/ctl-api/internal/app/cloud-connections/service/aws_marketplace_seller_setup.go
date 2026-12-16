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
	issuer := cloudconnections.IssuerFor(connection, s.issuer, s.sellerIssuer)
	eventsURL := cloudconnections.MarketplaceEventsURL(issuer, connection)
	token := cloudconnections.MarketplaceEventsToken(issuer, connection)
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
	authParametersJSON, _ := json.MarshalIndent(map[string]any{"ApiKeyAuthParameters": map[string]any{
		"ApiKeyName": cloudconnections.MarketplaceEventsTokenHeader, "ApiKeyValue": token,
	}}, "", "  ")
	response.CLI += awsMarketplaceSellerCLI(marketplaceSellerCLIInput{
		bucket:         bucket,
		name:           name,
		eventsRole:     "nuon-marketplace-events-" + connection.ID,
		eventsURL:      eventsURL,
		bucketPolicy:   string(bucketPolicyJSON),
		authParameters: string(authParametersJSON),
		eventsTrust:    string(trustJSON),
		eventPattern:   string(patternJSON),
	})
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

type marketplaceSellerCLIInput struct {
	bucket         string
	name           string
	eventsRole     string
	eventsURL      string
	bucketPolicy   string
	authParameters string
	eventsTrust    string
	eventPattern   string
}

func awsMarketplaceSellerCLI(in marketplaceSellerCLIInput) string {
	return fmt.Sprintf(`
# AWS Marketplace only sends agreement events in us-east-1, so every S3 and EventBridge command below targets it.
marketplace_region=%[1]s
bucket=%[2]s
marketplace_name=%[3]s
events_role_name=%[4]s
bucket_policy=$(cat <<'NUON_MARKETPLACE_BUCKET_POLICY'
%[5]s
NUON_MARKETPLACE_BUCKET_POLICY
)
auth_parameters=$(cat <<'NUON_MARKETPLACE_AUTH_PARAMETERS'
%[6]s
NUON_MARKETPLACE_AUTH_PARAMETERS
)
events_trust=$(cat <<'NUON_MARKETPLACE_EVENTS_TRUST'
%[7]s
NUON_MARKETPLACE_EVENTS_TRUST
)
event_pattern=$(cat <<'NUON_MARKETPLACE_EVENT_PATTERN'
%[8]s
NUON_MARKETPLACE_EVENT_PATTERN
)
if ! out=$(aws s3api head-bucket --bucket "$bucket" --expected-bucket-owner "$expected_account" --region "$marketplace_region" 2>&1); then
  if printf '%%s' "$out" | grep -Eq '404|Not Found|NoSuchBucket'; then
    aws s3api create-bucket --bucket "$bucket" --region "$marketplace_region"
  else
    printf '%%s\n' "$out" >&2
    exit 1
  fi
fi
aws s3api put-bucket-ownership-controls --bucket "$bucket" --region "$marketplace_region" --ownership-controls '{"Rules":[{"ObjectOwnership":"BucketOwnerEnforced"}]}'
aws s3api put-public-access-block --bucket "$bucket" --region "$marketplace_region" --public-access-block-configuration BlockPublicAcls=true,IgnorePublicAcls=true,BlockPublicPolicy=false,RestrictPublicBuckets=false
aws s3api put-bucket-encryption --bucket "$bucket" --region "$marketplace_region" --server-side-encryption-configuration '{"Rules":[{"ApplyServerSideEncryptionByDefault":{"SSEAlgorithm":"AES256"}}]}'
aws s3api put-bucket-policy --bucket "$bucket" --region "$marketplace_region" --policy "$bucket_policy"
if out=$(aws events describe-connection --name "$marketplace_name" --region "$marketplace_region" --output json 2>&1); then
  connection_arn=$(printf '%%s' "$out" | jq -er '.ConnectionArn')
  aws events update-connection --name "$marketplace_name" --region "$marketplace_region" --authorization-type API_KEY --auth-parameters "$auth_parameters" >/dev/null
elif printf '%%s' "$out" | grep -q ResourceNotFoundException; then
  connection_arn=$(aws events create-connection --name "$marketplace_name" --region "$marketplace_region" --authorization-type API_KEY --auth-parameters "$auth_parameters" --query ConnectionArn --output text)
else
  printf '%%s\n' "$out" >&2
  exit 1
fi
connection_state=
for attempt in 1 2 3 4 5 6 7 8 9 10 11 12 13 14 15 16 17 18 19 20; do
  connection_state=$(aws events describe-connection --name "$marketplace_name" --region "$marketplace_region" --query ConnectionState --output text)
  if [ "$connection_state" = AUTHORIZED ]; then
    break
  fi
  sleep 3
done
if [ "$connection_state" != AUTHORIZED ]; then
  printf 'The EventBridge connection %%s is %%s, expected AUTHORIZED.\n' "$marketplace_name" "$connection_state" >&2
  exit 1
fi
if out=$(aws events describe-api-destination --name "$marketplace_name" --region "$marketplace_region" --output json 2>&1); then
  destination_arn=$(printf '%%s' "$out" | jq -er '.ApiDestinationArn')
  aws events update-api-destination --name "$marketplace_name" --region "$marketplace_region" --connection-arn "$connection_arn" --invocation-endpoint %[9]s --http-method POST --invocation-rate-limit-per-second 10 >/dev/null
elif printf '%%s' "$out" | grep -q ResourceNotFoundException; then
  destination_arn=$(aws events create-api-destination --name "$marketplace_name" --region "$marketplace_region" --connection-arn "$connection_arn" --invocation-endpoint %[9]s --http-method POST --invocation-rate-limit-per-second 10 --query ApiDestinationArn --output text)
else
  printf '%%s\n' "$out" >&2
  exit 1
fi
events_role_created=false
if out=$(aws iam get-role --role-name "$events_role_name" --output json 2>&1); then
  aws iam update-assume-role-policy --role-name "$events_role_name" --policy-document "$events_trust"
elif printf '%%s' "$out" | grep -q NoSuchEntity; then
  aws iam create-role --role-name "$events_role_name" --assume-role-policy-document "$events_trust" >/dev/null
  events_role_created=true
else
  printf '%%s\n' "$out" >&2
  exit 1
fi
invoke_policy=$(jq -n --arg arn "$destination_arn" '{Version: "2012-10-17", Statement: [{Effect: "Allow", Action: "events:InvokeApiDestination", Resource: $arn}]}')
aws iam put-role-policy --role-name "$events_role_name" --policy-name invoke-api-destination --policy-document "$invoke_policy"
events_role_arn=$(aws iam get-role --role-name "$events_role_name" --query Role.Arn --output text)
if [ "$events_role_created" = true ]; then
  sleep 10
fi
aws events put-rule --name "$marketplace_name" --region "$marketplace_region" --event-pattern "$event_pattern" --state ENABLED >/dev/null
targets=$(jq -n --arg arn "$destination_arn" --arg role "$events_role_arn" '[{Id: "nuon", Arn: $arn, RoleArn: $role, RetryPolicy: {MaximumEventAgeInSeconds: 86400, MaximumRetryAttempts: 185}}]')
result=$(aws events put-targets --rule "$marketplace_name" --region "$marketplace_region" --targets "$targets" --output json)
if ! printf '%%s' "$result" | jq -e '.FailedEntryCount == 0' >/dev/null; then
  printf '%%s\n' "$result" >&2
  exit 1
fi
`, shellQuote(cloudconnections.MarketplaceSellerRegion), shellQuote(in.bucket), shellQuote(in.name), shellQuote(in.eventsRole),
		in.bucketPolicy, in.authParameters, in.eventsTrust, in.eventPattern, shellQuote(in.eventsURL))
}

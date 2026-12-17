package cloudformation

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/awslabs/goformation/v7/cloudformation"
	"github.com/pelletier/go-toml/v2"
	"github.com/stretchr/testify/require"

	"github.com/nuonco/nuon/services/ctl-api/internal"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
)

const scopeInstall = "mpinstall0000000000000000a"

func runnerRole(statements ...any) map[string]any {
	role := roleWithStatements(statements...)
	props := role["Properties"].(map[string]any)
	props["RoleName"] = scopeInstall + "-provision"
	props["Tags"] = []any{map[string]any{"Key": TagKeyRunnerAssumable, "Value": "true"}}
	return role
}

func inlineStatements(t *testing.T, role map[string]any) []map[string]any {
	t.Helper()
	doc := role["Properties"].(map[string]any)["Policies"].([]any)[0].(map[string]any)["PolicyDocument"].(map[string]any)
	var out []map[string]any
	for _, raw := range doc["Statement"].([]any) {
		out = append(out, raw.(map[string]any))
	}
	return out
}

func scopeStatements(t *testing.T, statements ...any) ([]map[string]any, error) {
	t.Helper()
	resources := map[string]any{"ProvisionRole": runnerRole(statements...)}
	if err := scopeRunnerRolePolicies(map[string]any{}, resources, scopeInstall, ""); err != nil {
		return nil, err
	}
	return inlineStatements(t, resources["ProvisionRole"].(map[string]any)), nil
}

func sub(body string) map[string]any { return map[string]any{"Fn::Sub": body} }

var (
	requestTag = map[string]any{"aws:RequestTag/install.nuon.co/id": scopeInstall}
	inRegion   = map[string]any{"aws:RequestedRegion": map[string]any{"Ref": "AWS::Region"}}
)

func eq(maps ...map[string]any) map[string]any {
	out := map[string]any{}
	for _, m := range maps {
		for k, v := range m {
			out[k] = v
		}
	}
	return map[string]any{"StringEquals": out}
}

func TestScopeRunnerRolePolicyRules(t *testing.T) {
	resourceTag := eq(map[string]any{"aws:ResourceTag/install.nuon.co/id": scopeInstall})
	cases := map[string]struct {
		in   map[string]any
		want []map[string]any
	}{
		"create gets the install request tag in the stack region, and the resource tag for what it uses": {
			in: map[string]any{"Sid": "Groups", "Effect": "Allow", "Action": "ec2:CreateSecurityGroup", "Resource": "*"},
			want: []map[string]any{
				{"Sid": "GroupsCreate", "Effect": "Allow", "Action": "ec2:CreateSecurityGroup", "Resource": "*", "Condition": eq(requestTag, inRegion)},
				{"Sid": "GroupsTagged", "Effect": "Allow", "Action": "ec2:CreateSecurityGroup", "Resource": "*", "Condition": resourceTag},
			},
		},
		"a create that uses no existing resource gets the install request tag alone": {
			in: map[string]any{"Sid": "Queues", "Effect": "Allow", "Action": "sqs:CreateQueue", "Resource": "*"},
			want: []map[string]any{
				{"Sid": "QueuesCreate", "Effect": "Allow", "Action": "sqs:CreateQueue", "Resource": "*", "Condition": eq(requestTag, inRegion)},
			},
		},
		"delete gets the install resource tag": {
			in: map[string]any{"Effect": "Allow", "Action": []any{"sqs:DeleteQueue", "ec2:TerminateInstances"}, "Resource": "*"},
			want: []map[string]any{
				{"Effect": "Allow", "Action": []any{"sqs:DeleteQueue", "ec2:TerminateInstances"}, "Resource": "*", "Condition": resourceTag},
			},
		},
		"a typed wildcard resource pinned by tag widens to every resource": {
			in: map[string]any{"Effect": "Allow", "Action": "logs:DeleteLogGroup", "Resource": "arn:aws:logs:*:*:log-group:*"},
			want: []map[string]any{
				{"Effect": "Allow", "Action": "logs:DeleteLogGroup", "Resource": "*", "Condition": resourceTag},
			},
		},
		"s3 is confined to buckets named after the install": {
			in: map[string]any{"Effect": "Allow", "Action": []any{"s3:CreateBucket", "s3:PutObject", "s3:GetObject"}, "Resource": "*"},
			want: []map[string]any{{
				"Effect": "Allow", "Action": []any{"s3:CreateBucket", "s3:PutObject", "s3:GetObject"},
				"Resource":  sub("arn:${AWS::Partition}:s3:::" + scopeInstall + "*"),
				"Condition": eq(inRegion),
			}},
		},
		"pass role is confined by role name and keeps its service condition": {
			in: map[string]any{
				"Effect": "Allow", "Action": "iam:PassRole", "Resource": "*",
				"Condition": map[string]any{"StringEquals": map[string]any{"iam:PassedToService": "eks.amazonaws.com"}},
			},
			want: []map[string]any{{
				"Effect": "Allow", "Action": "iam:PassRole",
				"Resource":  sub("arn:${AWS::Partition}:iam::${AWS::AccountId}:role/*" + scopeInstall + "*"),
				"Condition": map[string]any{"StringEquals": map[string]any{"iam:PassedToService": "eks.amazonaws.com"}},
			}},
		},
		"wildcard account becomes the stack account": {
			in: map[string]any{"Effect": "Allow", "Action": "dynamodb:PutItem", "Resource": "arn:aws:dynamodb:us-east-1:*:table/" + scopeInstall + "-kv"},
			want: []map[string]any{{
				"Effect": "Allow", "Action": "dynamodb:PutItem",
				"Resource": sub("arn:aws:dynamodb:us-east-1:${AWS::AccountId}:table/" + scopeInstall + "-kv"),
			}},
		},
		"wildcard account on an account-less resource type becomes empty": {
			in: map[string]any{
				"Effect": "Allow", "Action": "ec2:DescribeImages", "Resource": "arn:aws:ec2:*:*:image/ami-0123456789abcdef0",
			},
			want: []map[string]any{{"Effect": "Allow", "Action": "ec2:DescribeImages", "Resource": "arn:aws:ec2:*::image/ami-0123456789abcdef0"}},
		},
		"typed wildcard reads become every resource in the stack region": {
			in:   map[string]any{"Effect": "Allow", "Action": "acm:DescribeCertificate", "Resource": "arn:aws:acm:*:*:certificate/*"},
			want: []map[string]any{{"Effect": "Allow", "Action": "acm:DescribeCertificate", "Resource": "*", "Condition": eq(inRegion)}},
		},
		"regional reads stay on every resource in the stack region": {
			in:   map[string]any{"Effect": "Allow", "Action": []any{"ec2:DescribeInstances", "eks:List*"}, "Resource": "*"},
			want: []map[string]any{{"Effect": "Allow", "Action": []any{"ec2:DescribeInstances", "eks:List*"}, "Resource": "*", "Condition": eq(inRegion)}},
		},
		"global reads stay unconditioned": {
			in:   map[string]any{"Effect": "Allow", "Action": "iam:GetRole", "Resource": "*"},
			want: []map[string]any{{"Effect": "Allow", "Action": "iam:GetRole", "Resource": "*"}},
		},
		"a statement already pinned to the install is kept": {
			in:   map[string]any{"Effect": "Allow", "Action": "ec2:*", "Resource": "*", "Condition": resourceTag},
			want: []map[string]any{{"Effect": "Allow", "Action": "ec2:*", "Resource": "*", "Condition": resourceTag}},
		},
		"a named resource is kept": {
			in:   map[string]any{"Effect": "Allow", "Action": "s3:GetObject", "Resource": "arn:aws:s3:::acme-shared/*"},
			want: []map[string]any{{"Effect": "Allow", "Action": "s3:GetObject", "Resource": "arn:aws:s3:::acme-shared/*"}},
		},
		"tagging is allowed on install resources and while creating one": {
			in: map[string]any{"Effect": "Allow", "Action": "ec2:CreateTags", "Resource": "arn:aws:ec2:*:*:*"},
			want: []map[string]any{
				{"Effect": "Allow", "Action": "ec2:CreateTags", "Resource": "*", "Condition": resourceTag},
				{
					"Effect": "Allow", "Action": "ec2:CreateTags", "Resource": "*",
					"Condition": map[string]any{"Null": map[string]any{"ec2:CreateAction": "false"}},
				},
			},
		},
		"kms aliases are confined by name and their keys by tag": {
			in: map[string]any{"Effect": "Allow", "Action": "kms:CreateAlias", "Resource": "*"},
			want: []map[string]any{
				{"Effect": "Allow", "Action": "kms:CreateAlias", "Resource": sub("arn:${AWS::Partition}:kms:${AWS::Region}:${AWS::AccountId}:alias/" + scopeInstall + "*")},
				{"Effect": "Allow", "Action": "kms:CreateAlias", "Resource": "*", "Condition": resourceTag},
			},
		},
		"service-linked roles keep their service condition": {
			in: map[string]any{
				"Effect": "Allow", "Action": "iam:CreateServiceLinkedRole", "Resource": "*",
				"Condition": map[string]any{"StringEquals": map[string]any{"iam:AWSServiceName": "eks.amazonaws.com"}},
			},
			want: []map[string]any{{
				"Effect": "Allow", "Action": "iam:CreateServiceLinkedRole",
				"Resource":  sub("arn:${AWS::Partition}:iam::${AWS::AccountId}:role/aws-service-role/*"),
				"Condition": map[string]any{"StringEquals": map[string]any{"iam:AWSServiceName": "eks.amazonaws.com"}},
			}},
		},
		"named and broad resources split": {
			in: map[string]any{"Effect": "Allow", "Action": "sqs:DeleteQueue", "Resource": []any{"arn:aws:sqs:us-east-1:123456789012:" + scopeInstall + "-jobs", "*"}},
			want: []map[string]any{
				{"Effect": "Allow", "Action": "sqs:DeleteQueue", "Resource": "arn:aws:sqs:us-east-1:123456789012:" + scopeInstall + "-jobs"},
				{"Effect": "Allow", "Action": "sqs:DeleteQueue", "Resource": "*", "Condition": resourceTag},
			},
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			got, err := scopeStatements(t, tc.in)
			require.NoError(t, err)
			wantJSON, err := json.Marshal(tc.want)
			require.NoError(t, err)
			gotJSON, err := json.Marshal(got)
			require.NoError(t, err)
			require.JSONEq(t, string(wantJSON), string(gotJSON))
		})
	}
}

func TestScopeRunnerRolePolicyGapRules(t *testing.T) {
	resourceTag := eq(map[string]any{"aws:ResourceTag/install.nuon.co/id": scopeInstall})
	recordNames := map[string]any{"ForAllValues:StringLike": map[string]any{
		"route53:ChangeResourceRecordSetsNormalizedRecordNames": []any{scopeInstall + ".*", "*." + scopeInstall + ".*"},
	}}
	cases := map[string]struct {
		in   map[string]any
		want []map[string]any
	}{
		"api gateway path wildcards are broad and scoped by tag": {
			in: map[string]any{
				"Effect": "Allow", "Action": []any{"apigateway:POST", "apigateway:DELETE"},
				"Resource": []any{"arn:aws:apigateway:*::/apis", "arn:aws:apigateway:*::/apis/*", "arn:aws:apigateway:*::/restapis/*"},
			},
			want: []map[string]any{
				{"Effect": "Allow", "Action": "apigateway:POST", "Resource": "*", "Condition": eq(requestTag, inRegion)},
				{"Effect": "Allow", "Action": []any{"apigateway:POST", "apigateway:DELETE"}, "Resource": "*", "Condition": resourceTag},
			},
		},
		"api gateway reads stay on the paths in the stack region": {
			in: map[string]any{"Effect": "Allow", "Action": "apigateway:GET", "Resource": "arn:aws:apigateway:*::/restapis/*"},
			want: []map[string]any{
				{"Effect": "Allow", "Action": "apigateway:GET", "Resource": "arn:aws:apigateway:*::/restapis/*", "Condition": eq(inRegion)},
			},
		},
		"api gateway paths that name the install are kept": {
			in: map[string]any{"Effect": "Allow", "Action": "apigateway:PATCH", "Resource": "arn:aws:apigateway:*::/domainnames/api." + scopeInstall + ".*"},
			want: []map[string]any{
				{"Effect": "Allow", "Action": "apigateway:PATCH", "Resource": "arn:aws:apigateway:*::/domainnames/api." + scopeInstall + ".*"},
			},
		},
		"account-level actions keep every resource in the stack region": {
			in: map[string]any{"Effect": "Allow", "Action": []any{"logs:CreateLogDelivery", "logs:PutResourcePolicy", "logs:DescribeResourcePolicies", "cloudwatch:PutMetricData"}, "Resource": "*"},
			want: []map[string]any{
				{"Effect": "Allow", "Action": []any{"cloudwatch:PutMetricData", "logs:CreateLogDelivery", "logs:DescribeResourcePolicies", "logs:PutResourcePolicy"}, "Resource": "*", "Condition": eq(inRegion)},
			},
		},
		"database snapshots take any name from the install's clusters": {
			in: map[string]any{"Effect": "Allow", "Action": "rds:CreateDBClusterSnapshot", "Resource": "arn:aws:rds:*:*:cluster-snapshot:*"},
			want: []map[string]any{
				{"Effect": "Allow", "Action": "rds:CreateDBClusterSnapshot", "Resource": []any{
					sub("arn:${AWS::Partition}:rds:${AWS::Region}:${AWS::AccountId}:*:" + scopeInstall + "*"),
					sub("arn:${AWS::Partition}:rds:${AWS::Region}:${AWS::AccountId}:cluster-snapshot:*"),
				}},
			},
		},
		"cloud control calls support no tag condition": {
			in: map[string]any{"Effect": "Allow", "Action": []any{"cloudformation:CreateResource", "cloudformation:DeleteResource"}, "Resource": "*"},
			want: []map[string]any{
				{"Effect": "Allow", "Action": []any{"cloudformation:CreateResource", "cloudformation:DeleteResource"}, "Resource": "*", "Condition": eq(inRegion)},
			},
		},
		"record changes on the buyer's own domain are kept": {
			in: map[string]any{
				"Effect": "Allow", "Action": "route53:ChangeResourceRecordSets", "Resource": "arn:aws:route53:::hostedzone/*",
				"Condition": map[string]any{"ForAllValues:StringLike": map[string]any{
					"route53:ChangeResourceRecordSetsNormalizedRecordNames": []any{"_*.__NUON_INPUT_root_domain__", "__NUON_INPUT_root_domain__"},
				}},
			},
			want: []map[string]any{{
				"Effect": "Allow", "Action": "route53:ChangeResourceRecordSets", "Resource": sub("arn:${AWS::Partition}:route53:::hostedzone/*"),
				"Condition": map[string]any{"ForAllValues:StringLike": map[string]any{
					"route53:ChangeResourceRecordSetsNormalizedRecordNames": []any{"_*.__NUON_INPUT_root_domain__", "__NUON_INPUT_root_domain__"},
				}},
			}},
		},
		"one record name beyond the buyer's domain is confined": {
			in: map[string]any{
				"Effect": "Allow", "Action": "route53:ChangeResourceRecordSets", "Resource": "arn:aws:route53:::hostedzone/*",
				"Condition": map[string]any{"ForAllValues:StringLike": map[string]any{
					"route53:ChangeResourceRecordSetsNormalizedRecordNames": []any{"*.__NUON_INPUT_root_domain__", "*__NUON_INPUT_root_domain__"},
				}},
			},
			want: []map[string]any{{
				"Effect": "Allow", "Action": "route53:ChangeResourceRecordSets", "Resource": sub("arn:${AWS::Partition}:route53:::hostedzone/*"),
				"Condition": recordNames,
			}},
		},
		"record changes are confined to the install's names": {
			in: map[string]any{"Effect": "Allow", "Action": []any{"route53:ChangeResourceRecordSets", "route53:Get*", "route53:List*"}, "Resource": "arn:aws:route53:::hostedzone/*"},
			want: []map[string]any{
				{"Effect": "Allow", "Action": "route53:ChangeResourceRecordSets", "Resource": sub("arn:${AWS::Partition}:route53:::hostedzone/*"), "Condition": recordNames},
				{"Effect": "Allow", "Action": []any{"route53:Get*", "route53:List*"}, "Resource": "*"},
			},
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			got, err := scopeStatements(t, tc.in)
			require.NoError(t, err)
			wantJSON, err := json.Marshal(tc.want)
			require.NoError(t, err)
			gotJSON, err := json.Marshal(got)
			require.NoError(t, err)
			require.JSONEq(t, string(wantJSON), string(gotJSON))
		})
	}
}

func requireScopedTo(t *testing.T, in map[string]any, want []map[string]any) {
	t.Helper()
	got, err := scopeStatements(t, in)
	require.NoError(t, err)
	wantJSON, err := json.Marshal(want)
	require.NoError(t, err)
	gotJSON, err := json.Marshal(got)
	require.NoError(t, err)
	require.JSONEq(t, string(wantJSON), string(gotJSON))
}

func TestScopeRunnerRolePolicyConfinesDataReads(t *testing.T) {
	resourceTag := eq(map[string]any{"aws:ResourceTag/install.nuon.co/id": scopeInstall})
	regional := func(service, resource string) map[string]any {
		return sub("arn:${AWS::Partition}:" + service + ":${AWS::Region}:${AWS::AccountId}:" + resource)
	}
	cases := map[string]struct {
		in   map[string]any
		want []map[string]any
	}{
		"function code and environment need the install tag": {
			in: map[string]any{"Effect": "Allow", "Action": []any{"lambda:GetFunction", "lambda:GetFunctionConfiguration"}, "Resource": "*"},
			want: []map[string]any{
				{"Effect": "Allow", "Action": []any{"lambda:GetFunction", "lambda:GetFunctionConfiguration"}, "Resource": "*", "Condition": resourceTag},
			},
		},
		"layer code is confined to the install's layers": {
			in: map[string]any{"Effect": "Allow", "Action": "lambda:GetLayerVersion", "Resource": "*"},
			want: []map[string]any{{
				"Effect": "Allow", "Action": "lambda:GetLayerVersion",
				"Resource": []any{regional("lambda", "layer:"+scopeInstall+"*"), regional("lambda", "layer:"+scopeInstall+"*:*")},
			}},
		},
		"log events need a log group named or tagged with the install": {
			in: map[string]any{"Effect": "Allow", "Action": []any{"logs:FilterLogEvents", "logs:StartQuery", "logs:GetQueryResults"}, "Resource": "*"},
			want: []map[string]any{
				{"Effect": "Allow", "Action": []any{"logs:FilterLogEvents", "logs:StartQuery", "logs:GetQueryResults"}, "Resource": regional("logs", "log-group:*"+scopeInstall+"*")},
				{"Effect": "Allow", "Action": []any{"logs:FilterLogEvents", "logs:StartQuery", "logs:GetQueryResults"}, "Resource": "*", "Condition": resourceTag},
			},
		},
		"stack templates need the install tag": {
			in: map[string]any{"Effect": "Allow", "Action": []any{"cloudformation:GetTemplate", "cloudformation:GetTemplateSummary"}, "Resource": "*"},
			want: []map[string]any{
				{"Effect": "Allow", "Action": []any{"cloudformation:GetTemplate", "cloudformation:GetTemplateSummary"}, "Resource": "*", "Condition": resourceTag},
			},
		},
		"instance user data and console output need the install tag": {
			in: map[string]any{"Effect": "Allow", "Action": []any{"ec2:GetLaunchTemplateData", "ec2:GetConsoleOutput", "ec2:GetPasswordData"}, "Resource": "*"},
			want: []map[string]any{
				{"Effect": "Allow", "Action": []any{"ec2:GetLaunchTemplateData", "ec2:GetConsoleOutput", "ec2:GetPasswordData"}, "Resource": "*", "Condition": resourceTag},
			},
		},
		"image pulls are confined to the install's repositories": {
			in: map[string]any{"Effect": "Allow", "Action": []any{"ecr:BatchGetImage", "ecr:GetDownloadUrlForLayer", "ecr:GetAuthorizationToken"}, "Resource": "*"},
			want: []map[string]any{
				{"Effect": "Allow", "Action": []any{"ecr:BatchGetImage", "ecr:GetDownloadUrlForLayer"}, "Resource": regional("ecr", "repository/"+scopeInstall+"*")},
				{"Effect": "Allow", "Action": []any{"ecr:BatchGetImage", "ecr:GetDownloadUrlForLayer"}, "Resource": "*", "Condition": resourceTag},
				{"Effect": "Allow", "Action": "ecr:GetAuthorizationToken", "Resource": "*", "Condition": eq(inRegion)},
			},
		},
		"metadata reads stay on every resource in the stack region": {
			in: map[string]any{"Effect": "Allow", "Action": []any{"lambda:ListFunctions", "cloudformation:DescribeStacks", "ecs:DescribeClusters", "logs:DescribeLogGroups"}, "Resource": "*"},
			want: []map[string]any{{
				"Effect": "Allow", "Action": []any{"lambda:ListFunctions", "cloudformation:DescribeStacks", "ecs:DescribeClusters", "logs:DescribeLogGroups"},
				"Resource": "*", "Condition": eq(inRegion),
			}},
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) { requireScopedTo(t, tc.in, tc.want) })
	}
}

func TestScopeRunnerRolePolicyClassifiesCreates(t *testing.T) {
	resourceTag := eq(map[string]any{"aws:ResourceTag/install.nuon.co/id": scopeInstall})
	cases := map[string]struct {
		in   map[string]any
		want []map[string]any
	}{
		"registering a task definition creates it with the install tag": {
			in: map[string]any{"Effect": "Allow", "Action": []any{"ecs:RegisterTaskDefinition", "ecs:RegisterDaemonTaskDefinition"}, "Resource": "*"},
			want: []map[string]any{
				{"Effect": "Allow", "Action": []any{"ecs:RegisterTaskDefinition", "ecs:RegisterDaemonTaskDefinition"}, "Resource": "*", "Condition": eq(requestTag, inRegion)},
			},
		},
		"registering an image creates it from the install's snapshots": {
			in: map[string]any{"Effect": "Allow", "Action": "ec2:RegisterImage", "Resource": "*"},
			want: []map[string]any{
				{"Effect": "Allow", "Action": "ec2:RegisterImage", "Resource": "*", "Condition": eq(requestTag, inRegion)},
				{"Effect": "Allow", "Action": "ec2:RegisterImage", "Resource": "*", "Condition": resourceTag},
			},
		},
		"put actions that create a resource need the install request tag": {
			in: map[string]any{"Effect": "Allow", "Action": []any{"cloudwatch:PutMetricStream", "cloudwatch:PutCompositeAlarm", "logs:PutDestination", "logs:PutDeliverySource"}, "Resource": "*"},
			want: []map[string]any{{
				"Effect": "Allow", "Action": []any{"cloudwatch:PutMetricStream", "cloudwatch:PutCompositeAlarm", "logs:PutDestination", "logs:PutDeliverySource"},
				"Resource": "*", "Condition": eq(requestTag, inRegion),
			}},
		},
		"registering targets changes an existing target group": {
			in: map[string]any{"Effect": "Allow", "Action": []any{"elasticloadbalancing:RegisterTargets", "ecs:StartTask", "logs:PutMetricFilter"}, "Resource": "*"},
			want: []map[string]any{
				{"Effect": "Allow", "Action": []any{"elasticloadbalancing:RegisterTargets", "ecs:StartTask", "logs:PutMetricFilter"}, "Resource": "*", "Condition": resourceTag},
			},
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) { requireScopedTo(t, tc.in, tc.want) })
	}
}

func TestScopeRunnerRolePolicyScopesUnknownServicesByTag(t *testing.T) {
	resourceTag := eq(map[string]any{"aws:ResourceTag/install.nuon.co/id": scopeInstall})
	cases := map[string]struct {
		in   map[string]any
		want []map[string]any
	}{
		"creates need the install request tag in the stack region": {
			in: map[string]any{"Effect": "Allow", "Action": []any{"acmeservice:CreateWidget", "acmeservice:RunJob"}, "Resource": "*"},
			want: []map[string]any{
				{"Effect": "Allow", "Action": []any{"acmeservice:CreateWidget", "acmeservice:RunJob"}, "Resource": "*", "Condition": eq(requestTag, inRegion)},
				{"Effect": "Allow", "Action": []any{"acmeservice:CreateWidget", "acmeservice:RunJob"}, "Resource": "*", "Condition": resourceTag},
			},
		},
		"changes, data reads and put actions need the install resource tag": {
			in: map[string]any{"Effect": "Allow", "Action": []any{"acmeservice:DeleteWidget", "acmeservice:PutWidgetPolicy", "acmeservice:GetWidgetSecret", "acmeservice:Get*"}, "Resource": "*"},
			want: []map[string]any{{
				"Effect": "Allow", "Action": []any{"acmeservice:DeleteWidget", "acmeservice:PutWidgetPolicy", "acmeservice:GetWidgetSecret", "acmeservice:Get*"},
				"Resource": "*", "Condition": resourceTag,
			}},
		},
		"tagging is a change, not a create": {
			in: map[string]any{"Effect": "Allow", "Action": []any{"acmeservice:CreateTags", "acmeservice:CreateOrUpdateTags", "acmeservice:TagResource"}, "Resource": "*"},
			want: []map[string]any{{
				"Effect": "Allow", "Action": []any{"acmeservice:CreateTags", "acmeservice:CreateOrUpdateTags", "acmeservice:TagResource"},
				"Resource": "*", "Condition": resourceTag,
			}},
		},
		"metadata reads stay on every resource in the stack region": {
			in: map[string]any{"Effect": "Allow", "Action": []any{"acmeservice:DescribeWidget", "acmeservice:List*"}, "Resource": "*"},
			want: []map[string]any{{
				"Effect": "Allow", "Action": []any{"acmeservice:DescribeWidget", "acmeservice:List*"}, "Resource": "*", "Condition": eq(inRegion),
			}},
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) { requireScopedTo(t, tc.in, tc.want) })
	}
}

// iamResourceMatches applies IAM's ARN wildcards, where * also matches "/".
func iamResourceMatches(pattern, arn string) bool {
	re := "^" + strings.NewReplacer(`\*`, ".*", `\?`, ".").Replace(regexp.QuoteMeta(pattern)) + "$"
	return regexp.MustCompile(re).MatchString(arn)
}

// TestScopeRunnerRolePolicyCoversDatabaseSubnetGroups uses the name CloudFormation gives a
// subnet group in the nested VPC stack, which holds the stack name and not the install ID.
func TestScopeRunnerRolePolicyCoversDatabaseSubnetGroups(t *testing.T) {
	const rds = "arn:aws:rds:us-east-1:123456789012:"
	stmts, err := scopeStatements(t, map[string]any{
		"Effect": "Allow", "Action": []any{"rds:CreateDBCluster", "rds:CreateDBInstance", "rds:DeleteDBSubnetGroup", "rds:DeleteDBCluster"}, "Resource": "*",
	})
	require.NoError(t, err)
	allowed := func(action, arn string) bool {
		for _, stmt := range stmts {
			if !slices.Contains(extractStringList(stmt["Action"]), action) {
				continue
			}
			for _, r := range extractAnyList(stmt["Resource"]) {
				pattern, _, ok := extractARNPattern(r)
				require.True(t, ok)
				pattern = strings.NewReplacer("${AWS::Partition}", "aws", "${AWS::Region}", "us-east-1", "${AWS::AccountId}", "123456789012").Replace(pattern)
				if iamResourceMatches(pattern, arn) {
					return true
				}
			}
		}
		return false
	}

	subnetGroup := rds + "subgrp:nuon-install-abc12345-vpc-1a2b3c-rdsdbsubnetgroup-4d5e6f"
	for _, action := range []string{"rds:CreateDBCluster", "rds:CreateDBInstance"} {
		require.True(t, allowed(action, subnetGroup), action)
		require.True(t, allowed(action, rds+"cluster:"+scopeInstall+"-apps"), action)
		require.False(t, allowed(action, rds+"cluster:other"), action)
		require.False(t, allowed(action, rds+"db:other"), action)
	}
	require.False(t, allowed("rds:DeleteDBSubnetGroup", subnetGroup))
	require.False(t, allowed("rds:DeleteDBCluster", rds+"cluster:other"))
}

// TestScopeRunnerRolePolicyCoversSandboxIAMNames uses the names the aws-eks, aws-eks-karpenter
// and aws-min sandboxes give IAM entities. Their cluster name is the install ID.
func TestScopeRunnerRolePolicyCoversSandboxIAMNames(t *testing.T) {
	stmts, err := scopeStatements(t,
		map[string]any{"Effect": "Allow", "Action": []any{"iam:CreateRole", "iam:TagRole", "iam:CreatePolicy", "iam:CreateInstanceProfile", "iam:AddRoleToInstanceProfile"}, "Resource": "*"},
		map[string]any{"Effect": "Allow", "Action": "iam:PassRole", "Resource": "*"},
	)
	require.NoError(t, err)
	granted := map[string][]string{}
	for _, stmt := range stmts {
		for _, r := range extractAnyList(stmt["Resource"]) {
			pattern, _, ok := extractARNPattern(r)
			require.True(t, ok)
			pattern = strings.NewReplacer("${AWS::Partition}", "aws", "${AWS::AccountId}", "123456789012").Replace(pattern)
			for _, a := range extractStringList(stmt["Action"]) {
				granted[a] = append(granted[a], pattern)
			}
		}
	}
	allowed := func(action, arn string) bool {
		for _, p := range granted[action] {
			if iamResourceMatches(p, arn) {
				return true
			}
		}
		return false
	}

	arn := func(resource string) string { return "arn:aws:iam::123456789012:" + resource }
	covered := map[string][]string{
		"iam:CreateRole": {
			arn("role/" + scopeInstall + "-cluster-20261216093000000000000001"),
			arn("role/" + scopeInstall + "-provision"),
			arn("role/ebs-csi-" + scopeInstall),
			arn("role/alb-controller-" + scopeInstall),
			arn("role/external-dns-" + scopeInstall),
			arn("role/cert-manager-" + scopeInstall),
		},
		"iam:CreatePolicy": {
			arn("policy/" + scopeInstall + "-cluster-ClusterEncryption20261216093000000000000002"),
			arn("policy/ecr-access-" + scopeInstall),
		},
		"iam:CreateInstanceProfile": {arn("instance-profile/KarpenterNodeInstanceProfile-" + scopeInstall)},
		"iam:PassRole": {
			arn("role/" + scopeInstall + "-cluster-20261216093000000000000001"),
			arn("role/ebs-csi-" + scopeInstall),
		},
	}
	for action, arns := range covered {
		for _, a := range arns {
			require.True(t, allowed(action, a), "%s should allow %s, granted %v", action, a, granted[action])
		}
	}

	notCovered := []string{
		arn("role/ebs-csi-mpinstall0000000000000000b"),
		arn("role/karpenter-node-20261216093000000000000003"),
		arn("role/default-eks-node-group-20261216093000000000000004"),
		arn("role/KarpenterController-20261216093000000000000005"),
		arn("policy/AmazonEKS_EBS_CSI_Policy-20261216093000000000000006"),
		arn("policy/KarpenterController-20261216093000000000000007"),
		arn("instance-profile/KarpenterNodeInstanceProfile-mpinstall0000000000000000b"),
	}
	for _, a := range notCovered {
		for _, action := range []string{"iam:CreateRole", "iam:TagRole", "iam:CreatePolicy", "iam:CreateInstanceProfile", "iam:PassRole"} {
			require.False(t, allowed(action, a), "%s should not allow %s", action, a)
		}
	}
	for _, stmt := range stmts {
		require.NotContains(t, canonicalJSONKey(stmt["Condition"]), "aws:RequestTag", "IAM must not be scoped by request tag")
	}
}

func setHostedZoneLifecycle(t *testing.T, allow bool) {
	t.Helper()
	previous := allowHostedZoneLifecycle
	allowHostedZoneLifecycle = allow
	t.Cleanup(func() { allowHostedZoneLifecycle = previous })
}

func setAllowUnscopableReads(t *testing.T, allow bool) {
	t.Helper()
	previous := allowUnscopableReads
	allowUnscopableReads = allow
	t.Cleanup(func() { allowUnscopableReads = previous })
}

func TestScopeRunnerRolePolicyAllowsUnscopableReadsInTheStackRegion(t *testing.T) {
	setAllowUnscopableReads(t, true)
	paramARN := sub("arn:${AWS::Partition}:ssm:${AWS::Region}:${AWS::AccountId}:parameter/*" + scopeInstall + "*")
	cases := map[string]struct {
		in   map[string]any
		want []map[string]any
	}{
		"task definitions are read in the stack region": {
			in:   map[string]any{"Effect": "Allow", "Action": "ecs:DescribeTaskDefinition", "Resource": "*"},
			want: []map[string]any{{"Effect": "Allow", "Action": "ecs:DescribeTaskDefinition", "Resource": "*", "Condition": eq(inRegion)}},
		},
		"command output is read in the stack region": {
			in:   map[string]any{"Effect": "Allow", "Action": "ssm:GetCommandInvocation", "Resource": "*"},
			want: []map[string]any{{"Effect": "Allow", "Action": "ssm:GetCommandInvocation", "Resource": "*", "Condition": eq(inRegion)}},
		},
		"they share the statement of the other regional reads": {
			in: map[string]any{"Effect": "Allow", "Action": []any{"ecs:DescribeTaskDefinition", "ecs:DescribeClusters", "ssm:GetCommandInvocation"}, "Resource": "*"},
			want: []map[string]any{{
				"Effect": "Allow", "Action": []any{"ecs:DescribeTaskDefinition", "ecs:DescribeClusters", "ssm:GetCommandInvocation"},
				"Resource": "*", "Condition": eq(inRegion),
			}},
		},
		"a typed wildcard resource becomes every resource in the region": {
			in:   map[string]any{"Effect": "Allow", "Action": "ecs:DescribeTaskDefinition", "Resource": "arn:aws:ecs:*:*:task-definition/*"},
			want: []map[string]any{{"Effect": "Allow", "Action": "ecs:DescribeTaskDefinition", "Resource": "*", "Condition": eq(inRegion)}},
		},
		"a describe wildcard follows the same path": {
			in:   map[string]any{"Effect": "Allow", "Action": "ecs:Describe*", "Resource": "*"},
			want: []map[string]any{{"Effect": "Allow", "Action": "ecs:Describe*", "Resource": "*", "Condition": eq(inRegion)}},
		},
		"a get wildcard keeps parameter reads on the install's parameters": {
			in: map[string]any{"Effect": "Allow", "Action": "ssm:Get*", "Resource": "*"},
			want: []map[string]any{
				{"Effect": "Allow", "Action": "ssm:Get*", "Resource": paramARN},
				{"Effect": "Allow", "Action": "ssm:GetCommandInvocation", "Resource": "*", "Condition": eq(inRegion)},
			},
		},
		"parameter reads beside it stay pinned by name": {
			in: map[string]any{"Effect": "Allow", "Action": []any{"ssm:GetParameter", "ssm:GetCommandInvocation"}, "Resource": "*"},
			want: []map[string]any{
				{"Effect": "Allow", "Action": "ssm:GetParameter", "Resource": []any{
					sub("arn:${AWS::Partition}:ssm:${AWS::Region}::parameter/aws/service/*"),
					paramARN,
				}},
				{"Effect": "Allow", "Action": "ssm:GetCommandInvocation", "Resource": "*", "Condition": eq(inRegion)},
			},
		},
		"a service's own resource tag key pins the install": {
			in: map[string]any{
				"Effect": "Allow", "Action": "autoscaling:CreateOrUpdateTags", "Resource": "*",
				"Condition": eq(map[string]any{"autoscaling:ResourceTag/eks:cluster-name": scopeInstall}),
			},
			want: []map[string]any{
				{"Effect": "Allow", "Action": "autoscaling:CreateOrUpdateTags", "Resource": "*", "Condition": eq(map[string]any{"autoscaling:ResourceTag/eks:cluster-name": scopeInstall})},
			},
		},
		"ssm document reads stay pinned by name": {
			in: map[string]any{"Effect": "Allow", "Action": "ssm:GetDocument", "Resource": "*"},
			want: []map[string]any{
				{"Effect": "Allow", "Action": "ssm:GetDocument", "Resource": []any{
					sub("arn:${AWS::Partition}:ssm:${AWS::Region}:${AWS::AccountId}:document/*" + scopeInstall + "*"),
					sub("arn:${AWS::Partition}:ssm:${AWS::Region}::document/AWS-*"),
				}},
			},
		},
		"an excepted read does not loosen the changes beside it": {
			in: map[string]any{"Effect": "Allow", "Action": []any{"ecs:DescribeTaskDefinition", "ecs:RegisterTaskDefinition"}, "Resource": "*"},
			want: []map[string]any{
				{"Effect": "Allow", "Action": "ecs:DescribeTaskDefinition", "Resource": "*", "Condition": eq(inRegion)},
				{"Effect": "Allow", "Action": "ecs:RegisterTaskDefinition", "Resource": "*", "Condition": eq(requestTag, inRegion)},
			},
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) { requireScopedTo(t, tc.in, tc.want) })
	}

	t.Run("a wildcard that also covers changes is still rejected", func(t *testing.T) {
		for _, action := range []string{"ecs:*", "ssm:*"} {
			_, err := scopeStatements(t, map[string]any{"Effect": "Allow", "Action": action, "Resource": "*"})
			require.ErrorContains(t, err, "grants "+action+" on *", action)
		}
	})
}

func TestScopeRunnerRolePolicyRejectsUnscopableReadsBehindItsSwitch(t *testing.T) {
	setAllowUnscopableReads(t, false)
	cases := map[string]struct {
		action string
		want   string
	}{
		"task definition": {
			action: "ecs:DescribeTaskDefinition",
			want:   "grants ecs:DescribeTaskDefinition on *: has no resource to scope to the install, and it returns the container definitions, including environment variables, of every task definition in the account",
		},
		"command output": {
			action: "ssm:GetCommandInvocation",
			want:   "grants ssm:GetCommandInvocation on *: has no resource to scope to the install, and it returns the output of any command run in the account",
		},
		"describe wildcard": {action: "ecs:Describe*", want: "grants ecs:Describe* on *: covers ecs:describetaskdefinition, which cannot be scoped; list the actions explicitly"},
		"get wildcard":      {action: "ssm:Get*", want: "grants ssm:Get* on *: covers ssm:getcommandinvocation, which cannot be scoped; list the actions explicitly"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := scopeStatements(t, map[string]any{"Effect": "Allow", "Action": tc.action, "Resource": "*"})
			require.ErrorContains(t, err, tc.want)
		})
	}
}

func TestScopeRunnerRolePolicyAllowsHostedZoneLifecycleBehindItsSwitch(t *testing.T) {
	setHostedZoneLifecycle(t, true)
	got, err := scopeStatements(t, map[string]any{
		"Effect": "Allow", "Action": []any{"route53:CreateHostedZone", "route53:DeleteHostedZone", "route53:AssociateVPCWithHostedZone"}, "Resource": "*",
	})
	require.NoError(t, err)
	want := []map[string]any{
		{"Effect": "Allow", "Action": "route53:CreateHostedZone", "Resource": "*"},
		{"Effect": "Allow", "Action": []any{"route53:DeleteHostedZone", "route53:AssociateVPCWithHostedZone"}, "Resource": sub("arn:${AWS::Partition}:route53:::hostedzone/*")},
	}
	wantJSON, err := json.Marshal(want)
	require.NoError(t, err)
	gotJSON, err := json.Marshal(got)
	require.NoError(t, err)
	require.JSONEq(t, string(wantJSON), string(gotJSON))
}

func TestScopeRunnerRolePolicyMergesStatementsWithTheSameScope(t *testing.T) {
	resourceTag := eq(map[string]any{"aws:ResourceTag/install.nuon.co/id": scopeInstall})
	got, err := scopeStatements(t,
		map[string]any{"Sid": "Queues", "Effect": "Allow", "Action": []any{"sqs:DeleteQueue", "sqs:CreateQueue"}, "Resource": "*"},
		map[string]any{"Sid": "Instances", "Effect": "Allow", "Action": []any{"ec2:TerminateInstances", "ec2:RunInstances"}, "Resource": "*"},
		map[string]any{"Effect": "Allow", "Action": "sqs:DeleteQueue", "Resource": "*", "Condition": resourceTag},
		map[string]any{"Effect": "Allow", "Action": "s3:GetObject", "Resource": "arn:aws:s3:::acme-shared/*"},
		map[string]any{"Effect": "Allow", "Action": "s3:PutObject", "Resource": "arn:aws:s3:::acme-other/*"},
	)
	require.NoError(t, err)
	want := []map[string]any{
		{
			"Effect": "Allow", "Resource": "*", "Condition": resourceTag,
			"Action": []any{"ec2:RunInstances", "ec2:TerminateInstances", "sqs:DeleteQueue"},
		},
		{
			"Effect": "Allow", "Resource": "*", "Condition": eq(requestTag, inRegion),
			"Action": []any{"ec2:RunInstances", "sqs:CreateQueue"},
		},
		{
			"Sid": "InstancesNamed", "Effect": "Allow", "Action": "ec2:RunInstances",
			"Resource": sub("arn:${AWS::Partition}:ec2:${AWS::Region}::image/*"),
		},
		{"Effect": "Allow", "Action": "s3:GetObject", "Resource": "arn:aws:s3:::acme-shared/*"},
		{"Effect": "Allow", "Action": "s3:PutObject", "Resource": "arn:aws:s3:::acme-other/*"},
	}
	wantJSON, err := json.Marshal(want)
	require.NoError(t, err)
	gotJSON, err := json.Marshal(got)
	require.NoError(t, err)
	require.JSONEq(t, string(wantJSON), string(gotJSON))
}

func TestScopeRunnerRolePolicyRejectsUnscopableGrants(t *testing.T) {
	cases := map[string]struct {
		in   map[string]any
		want string
	}{
		"administrator":            {in: map[string]any{"Sid": "Admin", "Effect": "Allow", "Action": "*", "Resource": "*"}, want: "role ProvisionRole policy p statement Admin grants * on *: grants every action"},
		"every service":            {in: map[string]any{"Effect": "Allow", "Action": "*:*", "Resource": "*"}, want: "statement 0 grants *:* on *: grants actions across services"},
		"iam wildcard":             {in: map[string]any{"Effect": "Allow", "Action": "iam:*", "Resource": "*"}, want: "grants iam:* on *: is a wildcard over actions that need different scoping"},
		"service wildcard":         {in: map[string]any{"Effect": "Allow", "Action": "ec2:*", "Resource": "*"}, want: "grants ec2:* on *"},
		"wildcard over data reads": {in: map[string]any{"Effect": "Allow", "Action": "secretsmanager:Get*", "Resource": "*"}, want: "grants secretsmanager:Get* on *"},
		"wildcard on a typed arn":  {in: map[string]any{"Effect": "Allow", "Action": "ec2:*", "Resource": "arn:aws:ec2:*:*:instance/*"}, want: "grants ec2:* on arn:aws:ec2:*:${AWS::AccountId}:instance/*"},
		"no tag or name support":   {in: map[string]any{"Effect": "Allow", "Action": "route53:CreateHealthCheck", "Resource": "*"}, want: "scope Resource to the hosted zone ARN"},
		"hosted zone lifecycle": {
			in:   map[string]any{"Effect": "Allow", "Action": []any{"route53:CreateHostedZone", "route53:DeleteHostedZone"}, "Resource": "*"},
			want: "grants route53:DeleteHostedZone on *: manages whole Route 53 hosted zones, which cannot be scoped to the install; it needs a documented AWS Marketplace exception",
		},
		"account-wide setting": {
			in:   map[string]any{"Effect": "Allow", "Action": "ecs:PutAccountSetting", "Resource": "*"},
			want: "grants ecs:PutAccountSetting on *: has no resource to scope to the install, and it changes ECS settings for the whole account",
		},
		"api gateway collection": {
			in:   map[string]any{"Effect": "Allow", "Action": "execute-api:Invoke", "Resource": "arn:aws:execute-api:*:*:*"},
			want: "execute-api has no tag or name conditions; name the API ID in Resource",
		},
		"unknown service wildcard": {in: map[string]any{"Effect": "Allow", "Action": "acmeservice:*", "Resource": "*"}, want: "grants acmeservice:* on *: is a wildcard over actions that need different scoping"},
		"iam users":                {in: map[string]any{"Effect": "Allow", "Action": "iam:CreateUser", "Resource": "*"}, want: "acts on IAM users"},
		"not action":               {in: map[string]any{"Effect": "Allow", "NotAction": "iam:*", "Resource": "*"}, want: "uses NotAction"},
		"task definitions have no resource type": {
			in:   map[string]any{"Sid": "Ecs", "Effect": "Allow", "Action": "ecs:DescribeTaskDefinition", "Resource": "*"},
			want: "role ProvisionRole policy p statement Ecs grants ecs:DescribeTaskDefinition on *: has no resource to scope to the install, and it returns the container definitions, including environment variables, of every task definition in the account",
		},
		"a read wildcard that covers an unscopable data read": {
			in:   map[string]any{"Effect": "Allow", "Action": "ecs:Describe*", "Resource": "*"},
			want: "grants ecs:Describe* on *: covers ecs:describetaskdefinition, which cannot be scoped; list the actions explicitly",
		},
		"command output has no resource type": {
			in:   map[string]any{"Effect": "Allow", "Action": "ssm:GetCommandInvocation", "Resource": "*"},
			want: "grants ssm:GetCommandInvocation on *: has no resource to scope to the install, and it returns the output of any command run in the account",
		},
		"a read wildcard that covers data reads": {
			in:   map[string]any{"Effect": "Allow", "Action": "lambda:Get*", "Resource": "*"},
			want: "grants lambda:Get* on *: is a wildcard over actions that need different scoping; list the actions explicitly",
		},
		"service-linked role without a service": {
			in:   map[string]any{"Effect": "Allow", "Action": "iam:CreateServiceLinkedRole", "Resource": "*"},
			want: "needs an iam:AWSServiceName condition",
		},
		"caller tags do not pin the install": {
			in: map[string]any{
				"Effect": "Allow", "Action": "route53:DeleteHostedZone", "Resource": "*",
				"Condition": map[string]any{"StringEquals": map[string]any{"aws:PrincipalTag/install": scopeInstall}},
			},
			want: "grants route53:DeleteHostedZone",
		},
		"user agent does not pin the install": {
			in: map[string]any{
				"Effect": "Allow", "Action": "route53:DeleteHostedZone", "Resource": "*",
				"Condition": map[string]any{"StringEquals": map[string]any{"aws:UserAgent": scopeInstall}},
			},
			want: "grants route53:DeleteHostedZone",
		},
		"request tag does not bypass scoping": {
			in: map[string]any{
				"Effect": "Allow", "Action": "route53:DeleteHostedZone", "Resource": "*",
				"Condition": map[string]any{"StringEquals": map[string]any{"aws:RequestTag/install.nuon.co/id": scopeInstall}},
			},
			want: "grants route53:DeleteHostedZone",
		},
		"stringlike on resource tag does not bypass scoping": {
			in: map[string]any{
				"Effect": "Allow", "Action": "route53:DeleteHostedZone", "Resource": "*",
				"Condition": map[string]any{"StringLike": map[string]any{"aws:ResourceTag/install.nuon.co/id": "*" + scopeInstall + "*"}},
			},
			want: "grants route53:DeleteHostedZone",
		},
		"batch get secret value cannot be scoped": {
			in:   map[string]any{"Effect": "Allow", "Action": "secretsmanager:BatchGetSecretValue", "Resource": "*"},
			want: "grants secretsmanager:BatchGetSecretValue",
		},
	}
	setHostedZoneLifecycle(t, false)
	setAllowUnscopableReads(t, false)
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := scopeStatements(t, tc.in)
			require.Error(t, err)
			require.Contains(t, err.Error(), "AWS Marketplace rejects runner role grants that are not scoped to the install")
			require.Contains(t, err.Error(), tc.want)
		})
	}

	t.Run("every offense is listed", func(t *testing.T) {
		_, err := scopeStatements(t,
			map[string]any{"Effect": "Allow", "Action": []any{"ec2:*", "sqs:DeleteQueue"}, "Resource": "*"},
			map[string]any{"Effect": "Allow", "Action": "route53:CreateHostedZone", "Resource": "*"},
		)
		require.ErrorContains(t, err, "statement 0 grants ec2:* on *")
		require.ErrorContains(t, err, "statement 1 grants route53:CreateHostedZone on *")
		require.NotContains(t, err.Error(), "sqs:DeleteQueue")
	})

	t.Run("aws managed policies", func(t *testing.T) {
		role := runnerRole(map[string]any{"Effect": "Allow", "Action": "ec2:DescribeInstances", "Resource": "*"})
		role["Properties"].(map[string]any)["ManagedPolicyArns"] = []any{"arn:aws:iam::aws:policy/AdministratorAccess"}
		err := scopeRunnerRolePolicies(map[string]any{}, map[string]any{"ProvisionRole": role}, scopeInstall, "")
		require.ErrorContains(t, err, "role ProvisionRole: attaches the AWS managed policy AdministratorAccess")
	})

	t.Run("parameters in ARNs need a default and a pattern", func(t *testing.T) {
		stmt := map[string]any{"Effect": "Allow", "Action": "sqs:DeleteQueue", "Resource": sub("arn:aws:sqs:${AWS::Region}:${AWS::AccountId}:${QueuePrefix}-jobs")}
		params := map[string]any{"QueuePrefix": map[string]any{"Type": "String"}}
		err := scopeRunnerRolePolicies(map[string]any{"Parameters": params}, map[string]any{"ProvisionRole": runnerRole(stmt)}, scopeInstall, "")
		require.ErrorContains(t, err, "references parameter QueuePrefix, which needs a Default and an AllowedPattern")

		params["QueuePrefix"] = map[string]any{"Type": "String", "Default": "acme", "AllowedPattern": "^[a-z]+$"}
		require.NoError(t, scopeRunnerRolePolicies(map[string]any{"Parameters": params}, map[string]any{"ProvisionRole": runnerRole(stmt)}, scopeInstall, ""))
	})
}

func TestScopeRunnerRolePolicyLeavesOtherRolesAlone(t *testing.T) {
	stmt := map[string]any{"Effect": "Allow", "Action": "logs:CreateLogGroup", "Resource": "*"}
	resources := map[string]any{"PhoneHomeRole": roleWithStatements(stmt)}
	require.NoError(t, scopeRunnerRolePolicies(map[string]any{}, resources, scopeInstall, ""))
	require.Equal(t, []map[string]any{stmt}, inlineStatements(t, resources["PhoneHomeRole"].(map[string]any)))
}

func TestScopeRunnerRolePolicyReachesAttachedPolicies(t *testing.T) {
	broad := func() map[string]any {
		return map[string]any{
			"Version":   "2012-10-17",
			"Statement": []any{map[string]any{"Effect": "Allow", "Action": "sqs:DeleteQueue", "Resource": "*"}},
		}
	}
	resources := map[string]any{
		"ProvisionRole": runnerRole(),
		"Shared": map[string]any{"Type": "AWS::IAM::Policy", "Properties": map[string]any{
			"PolicyName":     "shared",
			"Roles":          []any{map[string]any{"Fn::If": []any{"Enabled", map[string]any{"Ref": "ProvisionRole"}, map[string]any{"Ref": "AWS::NoValue"}}}},
			"PolicyDocument": broad(),
		}},
		"ByName": map[string]any{"Type": "AWS::IAM::Policy", "Properties": map[string]any{
			"PolicyName": "by-name", "Roles": []any{scopeInstall + "-provision"}, "PolicyDocument": broad(),
		}},
		"Named":      map[string]any{"Type": "AWS::IAM::ManagedPolicy", "Properties": map[string]any{"PolicyDocument": broad()}},
		"Unattached": map[string]any{"Type": "AWS::IAM::ManagedPolicy", "Properties": map[string]any{"PolicyDocument": broad()}},
	}
	resources["ProvisionRole"].(map[string]any)["Properties"].(map[string]any)["ManagedPolicyArns"] = []any{map[string]any{"Ref": "Named"}}
	require.NoError(t, scopeRunnerRolePolicies(map[string]any{}, resources, scopeInstall, ""))

	condition := func(id string) any {
		stmt := resources[id].(map[string]any)["Properties"].(map[string]any)["PolicyDocument"].(map[string]any)["Statement"].([]any)[0]
		return stmt.(map[string]any)["Condition"]
	}
	for _, id := range []string{"Shared", "ByName", "Named"} {
		require.NotNil(t, condition(id), id)
	}
	require.Nil(t, condition("Unattached"))
}

func TestScopeRunnerRolePolicyKeepsManagedPoliciesUnderTheLimit(t *testing.T) {
	var queues []any
	for i := 0; i < 180; i++ {
		queues = append(queues, fmt.Sprintf("arn:aws:sqs:*:*:acme-queue-%03d", i))
	}
	statement := map[string]any{"Effect": "Allow", "Action": "sqs:DeleteQueue", "Resource": queues}
	policy := map[string]any{"Type": "AWS::IAM::ManagedPolicy", "Properties": map[string]any{
		"PolicyDocument": map[string]any{"Version": "2012-10-17", "Statement": []any{statement}},
	}}
	before, err := renderedPolicyDocumentLength(policy)
	require.NoError(t, err)
	require.LessOrEqual(t, before, maxManagedPolicyChars)

	role := runnerRole()
	role["Properties"].(map[string]any)["ManagedPolicyArns"] = []any{map[string]any{"Ref": "Named"}}
	err = scopeRunnerRolePolicies(map[string]any{}, map[string]any{"ProvisionRole": role, "Named": policy}, scopeInstall, "")
	require.ErrorContains(t, err, "managed policy Named is")
	require.ErrorContains(t, err, "once scoped to the install, over the 6144 character IAM limit")
}

func representativePolicy(statements ...map[string]any) []byte {
	raw, _ := json.Marshal(map[string]any{"Version": "2012-10-17", "Statement": statements})
	return []byte(strings.ReplaceAll(string(raw), "{install}", scopeInstall))
}

func representativeAppTemplate(t *testing.T) []byte {
	t.Helper()
	all := func(actions ...string) map[string]any {
		return map[string]any{"Effect": "Allow", "Action": actions, "Resource": "*"}
	}
	provision := representativePolicy(
		all("ec2:Describe*", "eks:Describe*", "eks:List*", "iam:GetRole", "iam:ListAttachedRolePolicies", "s3:ListAllMyBuckets",
			"kms:DescribeKey", "logs:DescribeLogGroups", "autoscaling:Describe*", "elasticloadbalancing:Describe*", "sts:GetCallerIdentity", "ssm:GetParameter"),
		all("ec2:CreateVpc", "ec2:DeleteVpc", "ec2:CreateSubnet", "ec2:DeleteSubnet", "ec2:CreateSecurityGroup", "ec2:DeleteSecurityGroup",
			"ec2:AuthorizeSecurityGroupIngress", "ec2:RevokeSecurityGroupIngress", "ec2:CreateTags", "ec2:RunInstances", "ec2:TerminateInstances",
			"ec2:CreateLaunchTemplate", "ec2:DeleteLaunchTemplate", "ec2:CreateNatGateway", "ec2:AllocateAddress", "ec2:ReleaseAddress"),
		all("eks:CreateCluster", "eks:DeleteCluster", "eks:UpdateClusterConfig", "eks:CreateNodegroup", "eks:DeleteNodegroup", "eks:TagResource",
			"eks:CreateAccessEntry", "eks:AssociateAccessPolicy", "eks:CreateAddon", "eks:DeleteAddon"),
		all("iam:CreateRole", "iam:DeleteRole", "iam:TagRole", "iam:AttachRolePolicy", "iam:DetachRolePolicy", "iam:PutRolePolicy", "iam:DeleteRolePolicy",
			"iam:CreateInstanceProfile", "iam:DeleteInstanceProfile", "iam:AddRoleToInstanceProfile", "iam:RemoveRoleFromInstanceProfile",
			"iam:CreatePolicy", "iam:DeletePolicy", "iam:CreateOpenIDConnectProvider", "iam:DeleteOpenIDConnectProvider"),
		map[string]any{
			"Effect": "Allow", "Action": "iam:CreateServiceLinkedRole", "Resource": "*",
			"Condition": map[string]any{"StringEquals": map[string]any{"iam:AWSServiceName": []any{"eks.amazonaws.com", "autoscaling.amazonaws.com", "elasticloadbalancing.amazonaws.com"}}},
		},
		map[string]any{
			"Effect": "Allow", "Action": "iam:PassRole", "Resource": "*",
			"Condition": map[string]any{"StringEquals": map[string]any{"iam:PassedToService": []any{"eks.amazonaws.com", "ec2.amazonaws.com"}}},
		},
		all("s3:CreateBucket", "s3:DeleteBucket", "s3:PutBucketTagging", "s3:PutEncryptionConfiguration", "s3:PutBucketPolicy", "s3:GetObject", "s3:PutObject", "s3:DeleteObject"),
		all("kms:CreateKey", "kms:ScheduleKeyDeletion", "kms:TagResource", "kms:CreateAlias", "kms:DeleteAlias", "kms:EnableKeyRotation"),
		map[string]any{"Effect": "Allow", "Action": []any{"logs:CreateLogGroup", "logs:DeleteLogGroup", "logs:PutRetentionPolicy", "logs:TagResource"}, "Resource": "arn:aws:logs:*:*:log-group:*"},
		all("elasticloadbalancing:CreateLoadBalancer", "elasticloadbalancing:DeleteLoadBalancer", "elasticloadbalancing:CreateTargetGroup",
			"elasticloadbalancing:DeleteTargetGroup", "elasticloadbalancing:CreateListener", "elasticloadbalancing:DeleteListener",
			"elasticloadbalancing:AddTags", "elasticloadbalancing:ModifyLoadBalancerAttributes"),
		all("autoscaling:CreateAutoScalingGroup", "autoscaling:UpdateAutoScalingGroup", "autoscaling:DeleteAutoScalingGroup", "autoscaling:CreateOrUpdateTags"),
		all("dynamodb:CreateTable", "dynamodb:DeleteTable", "dynamodb:DescribeTable"),
		all("secretsmanager:CreateSecret", "secretsmanager:DeleteSecret", "secretsmanager:GetSecretValue", "secretsmanager:PutSecretValue"),
	)
	maintenance := representativePolicy(
		all("eks:UpdateNodegroupConfig", "eks:UpdateNodegroupVersion", "eks:DescribeNodegroup", "ec2:Describe*", "ec2:RebootInstances", "secretsmanager:GetSecretValue"),
		map[string]any{"Effect": "Allow", "Action": []any{"s3:GetObject", "s3:ListBucket"}, "Resource": []any{"arn:aws:s3:::{install}-*", "arn:aws:s3:::{install}-*/*"}},
	)
	deprovision := representativePolicy(
		all("ec2:DeleteVpc", "ec2:DeleteSubnet", "ec2:TerminateInstances", "eks:DeleteCluster", "eks:DeleteNodegroup", "s3:DeleteBucket", "s3:DeleteObject"),
		map[string]any{"Effect": "Allow", "Action": []any{"iam:DeleteRole", "iam:DetachRolePolicy"}, "Resource": "arn:aws:iam::*:role/{install}-*"},
	)

	role := func(name, stackName string, roleType app.AWSIAMRoleType) app.AppAWSIAMRoleConfig {
		return app.AppAWSIAMRoleConfig{
			Type: roleType, Name: scopeInstall + "-" + name,
			CloudFormationStackName: stackName, CloudFormationStackParamName: stackName + "Enabled",
		}
	}
	inp := rolesTestInput()
	inp.Install.ID = scopeInstall
	provisionRole := role("provision", "RunnerProvisionRole", app.AWSIAMRoleTypeRunnerProvision)
	provisionRole.Policies = []app.AppAWSIAMPolicyConfig{{Name: "provision", Contents: provision, CloudFormationStackName: "ProvisionPolicy"}}
	maintenanceRole := role("maintenance", "RunnerMaintenanceRole", app.AWSIAMRoleTypeRunnerMaintenance)
	maintenanceRole.NamedPolicyNames = []string{"operate"}
	deprovisionRole := role("deprovision", "RunnerDeprovisionRole", app.AWSIAMRoleTypeRunnerDeprovision)
	deprovisionRole.NamedPolicyNames = []string{"operate"}
	deprovisionRole.Policies = []app.AppAWSIAMPolicyConfig{{Name: "deprovision", Contents: deprovision, CloudFormationStackName: "RunnerDeprovisionPolicy"}}
	inp.AppCfg.PermissionsConfig.Roles = []app.AppAWSIAMRoleConfig{provisionRole, maintenanceRole, deprovisionRole}
	inp.AppCfg.PermissionsConfig.NamedPolicies = []app.AppNamedIAMPolicyConfig{{Name: "operate", Contents: maintenance, CloudFormationStackName: "OperatePolicy"}}
	inp.AppCfg.BreakGlassConfig.Roles = nil
	inp.AppCfg.PermissionsConfig.CustomRoles = nil

	tpl := &Templates{cfg: &internal.Config{}}
	tmpl := cloudformation.NewTemplate()
	for id, rsrc := range tpl.getRolesResources(inp, tagBuilder{installID: scopeInstall}) {
		tmpl.Resources[id] = rsrc
	}
	raw, err := tmpl.JSON()
	require.NoError(t, err)
	var doc map[string]any
	require.NoError(t, json.Unmarshal(raw, &doc))
	doc["Resources"].(map[string]any)["PhoneHomeFunction"] = phoneHomeFixture(scopeInstall)
	raw, err = json.Marshal(doc)
	require.NoError(t, err)
	return raw
}

var rehearsalRoleTypes = map[string]app.AWSIAMRoleType{
	"provision":   app.AWSIAMRoleTypeRunnerProvision,
	"maintenance": app.AWSIAMRoleTypeRunnerMaintenance,
	"deprovision": app.AWSIAMRoleTypeRunnerDeprovision,
}

type rehearsalRoleFile struct {
	Type     string `toml:"type"`
	Name     string `toml:"name"`
	Policies []struct {
		Name     string `toml:"name"`
		Contents string `toml:"contents"`
	} `toml:"policies"`
}

// rehearsalRunnerRoles builds the runner roles of the app whose policy files match glob, from
// the role .toml files next to them, or one provision role holding every file when there are
// none.
func rehearsalRunnerRoles(t *testing.T, glob string) []app.AppAWSIAMRoleConfig {
	t.Helper()
	files, err := filepath.Glob(glob)
	require.NoError(t, err)
	require.NotEmpty(t, files)
	readPolicy := func(path string) []byte {
		raw, err := os.ReadFile(path)
		require.NoError(t, err)
		return []byte(renderRehearsalTemplate(string(raw), scopeInstall))
	}
	newRole := func(typ, name string) app.AppAWSIAMRoleConfig {
		stackName := "Runner" + strings.ToUpper(typ[:1]) + typ[1:] + "Role"
		return app.AppAWSIAMRoleConfig{
			Type: rehearsalRoleTypes[typ], Name: name,
			CloudFormationStackName: stackName, CloudFormationStackParamName: stackName + "Enabled",
		}
	}

	var roles []app.AppAWSIAMRoleConfig
	seen := map[string]bool{}
	for _, f := range files {
		dir := filepath.Dir(f)
		if seen[dir] {
			continue
		}
		seen[dir] = true
		tomls, err := filepath.Glob(filepath.Join(dir, "*.toml"))
		require.NoError(t, err)
		for _, path := range tomls {
			raw, err := os.ReadFile(path)
			require.NoError(t, err)
			var file rehearsalRoleFile
			require.NoError(t, toml.Unmarshal(raw, &file), path)
			if _, ok := rehearsalRoleTypes[file.Type]; !ok || len(file.Policies) == 0 {
				continue
			}
			role := newRole(file.Type, renderRehearsalTemplate(file.Name, scopeInstall))
			for i, p := range file.Policies {
				role.Policies = append(role.Policies, app.AppAWSIAMPolicyConfig{
					Name: p.Name, Contents: readPolicy(filepath.Join(dir, p.Contents)),
					CloudFormationStackName: fmt.Sprintf("%sPolicy%d", role.CloudFormationStackName, i),
				})
			}
			roles = append(roles, role)
		}
	}
	if len(roles) == 0 {
		role := newRole("provision", scopeInstall+"-provision")
		for i, f := range files {
			role.Policies = append(role.Policies, app.AppAWSIAMPolicyConfig{
				Name: fmt.Sprintf("p%02d", i), Contents: readPolicy(f), CloudFormationStackName: fmt.Sprintf("ProvisionPolicy%02d", i),
			})
		}
		roles = append(roles, role)
	}
	return roles
}

func TestRehearsalScopedRunnerRolesWhenProvided(t *testing.T) {
	glob := os.Getenv("NUON_REHEARSAL_POLICY_GLOB")
	if glob == "" {
		t.Skip("NUON_REHEARSAL_POLICY_GLOB not set")
	}
	roles := rehearsalRunnerRoles(t, glob)
	for _, role := range roles {
		before := 0
		for _, p := range role.Policies {
			var doc any
			require.NoError(t, json.Unmarshal(p.Contents, &doc))
			n, err := policyDocumentChars(doc)
			require.NoError(t, err)
			before += n
		}
		t.Logf("role %s: %d policies, %d characters before scoping", role.CloudFormationStackName, len(role.Policies), before)
	}

	inp := rolesTestInput()
	inp.Install.ID = scopeInstall
	inp.AppCfg.PermissionsConfig.Roles = roles
	inp.AppCfg.BreakGlassConfig.Roles = nil
	inp.AppCfg.PermissionsConfig.CustomRoles = nil
	tmpl := cloudformation.NewTemplate()
	for id, rsrc := range (&Templates{cfg: &internal.Config{}}).getRolesResources(inp, tagBuilder{installID: scopeInstall}) {
		tmpl.Resources[id] = rsrc
	}
	raw, err := tmpl.JSON()
	require.NoError(t, err)
	var doc map[string]any
	require.NoError(t, json.Unmarshal(raw, &doc))
	doc["Resources"].(map[string]any)["PhoneHomeFunction"] = phoneHomeFixture(scopeInstall)
	raw, err = json.Marshal(doc)
	require.NoError(t, err)

	out, err := ToMarketplaceTemplate(raw, []MarketplaceIdentity{
		{Sentinel: scopeInstall, SecretKey: "install_id"},
		{Sentinel: "mpphonehome00000000000000a", SecretKey: "phone_home_id"},
		{Sentinel: "mpinputrootdomain000000000a", SecretKey: MarketplaceInputSecretKey("root_domain")},
	}, nil)
	require.NoError(t, err)
	var got map[string]any
	require.NoError(t, json.Unmarshal(out, &got))
	resources := got["Resources"].(map[string]any)

	totals, err := inlinePolicyTotals(resources, worstCasePolicyDocumentChars)
	require.NoError(t, err)
	for _, role := range roles {
		id := role.CloudFormationStackName
		rendered := 0
		for _, p := range role.Policies {
			n, err := renderedPolicyDocumentLength(resources[p.CloudFormationStackName].(map[string]any))
			require.NoError(t, err)
			rendered += n
		}
		arns, _ := resources[id].(map[string]any)["Properties"].(map[string]any)["ManagedPolicyArns"].([]any)
		t.Logf("role %s: %d inline characters rendered worst case, %d in its own policies rendered worst case, %d generated managed policies",
			id, totals[id], rendered, len(arns))
		require.LessOrEqual(t, totals[id], maxInlinePolicyChars)
	}
	boundary := resources[workloadBoundaryID].(map[string]any)
	renderedLen, err := renderedPolicyDocumentLength(boundary)
	require.NoError(t, err)
	t.Logf("worst-case rendered boundary length = %d / %d, %d resources", renderedLen, maxManagedPolicyChars, len(resources))
	require.LessOrEqual(t, renderedLen, maxManagedPolicyChars)
	requireNoUnpinnedPolicyAttach(t, resources)
	requireNoTypelessWildcardARN(t, boundary)
	requireNoSensitiveActionsBesideBroadResources(t, boundary)
}

func isReadAction(action string) bool {
	plan, reason := planAction(action)
	return reason == "" && len(plan.kinds) == 1 && plan.kinds[0] == scopeRead
}

func TestMarketplaceTemplateImagePull(t *testing.T) {
	push := map[string]any{"Effect": "Allow", "Action": []string{"ecr:PutImage", "ecr:GetAuthorizationToken"}, "Resource": "*"}
	reader := runnerRole(map[string]any{"Effect": "Allow", "Action": []string{"ecr:BatchGetImage", "ecr:GetAuthorizationToken"}, "Resource": "*"})
	resourceProperties(reader)["RoleName"] = scopeInstall + "-reader"
	custom := runnerRole(push)
	resourceProperties(custom)["RoleName"] = scopeInstall + "-custom"
	raw := overflowTemplate(t, []any{push}, map[string]any{
		"ReaderRole": reader, "CustomRole": custom, "OtherRole": roleWithInlinePolicy([]string{"ecr:PutImage", "ecr:GetAuthorizationToken"}),
	})
	ids := []MarketplaceIdentity{{Sentinel: scopeInstall, SecretKey: "install_id"}, {Sentinel: "mpphonehome00000000000000a", SecretKey: "phone_home_id"}}
	for name, tc := range map[string]struct {
		prefix  string
		invalid bool
	}{
		"nested prefix":  {prefix: "acme/product-1"},
		"not configured": {},
		"wildcard":       {prefix: "acme/*", invalid: true},
		"empty segment":  {prefix: "acme//app", invalid: true},
		"substitution":   {prefix: "${AWS::Region}", invalid: true},
		"identity":       {prefix: scopeInstall, invalid: true},
		"too long":       {prefix: strings.Repeat("x", 255), invalid: true},
	} {
		t.Run(name, func(t *testing.T) {
			out, err := ToMarketplaceTemplateWithOptions(raw, ids, MarketplaceOptions{
				Package: &MarketplacePackage{S3BucketName: "acme", S3BucketRegion: "us-west-2"}, RepositoryPrefix: tc.prefix,
			})
			if tc.invalid {
				require.ErrorContains(t, err, "repository_prefix")
				return
			}
			require.NoError(t, err)
			if tc.prefix == "" {
				require.NotContains(t, string(out), "MarketplaceImagePull")
				return
			}
			var got map[string]any
			require.NoError(t, json.Unmarshal(out, &got))
			resources := got["Resources"].(map[string]any)
			require.NoError(t, validateResourceLimits("package", resources, worstCasePolicyDocumentChars))
			arn := "arn:aws:ecr:us-east-1:709825985650:repository/acme/product-1/*"
			require.Equal(t, 2, strings.Count(string(out), "MarketplaceImagePull"))
			for _, id := range []string{"ProvisionRole", "CustomRole"} {
				policies := resourceProperties(resources[id])["Policies"].([]any)
				policy := policies[len(policies)-1].(map[string]any)
				require.Equal(t, "MarketplaceImagePull", policy["PolicyName"])
				require.Equal(t, []any{
					map[string]any{"Effect": "Allow", "Resource": "*", "Action": "ecr:GetAuthorizationToken", "Condition": eq(map[string]any{"aws:RequestedRegion": "us-east-1"})},
					map[string]any{"Effect": "Allow", "Resource": arn, "Action": []any{"ecr:BatchCheckLayerAvailability", "ecr:BatchGetImage", "ecr:GetDownloadUrlForLayer"}},
				}, policy["PolicyDocument"].(map[string]any)["Statement"])
			}
			require.NotContains(t, canonicalJSONKey(resources["ReaderRole"]), "709825985650")
			require.Contains(t, canonicalJSONKey(resources["ProvisionPolicy"]), "aws:ResourceTag/")
			boundary := resources[workloadBoundaryID].(map[string]any)
			require.Contains(t, canonicalJSONKey(boundary), arn)
			n, err := renderedPolicyDocumentLength(boundary)
			require.NoError(t, err)
			require.LessOrEqual(t, n, maxManagedPolicyChars)
		})
	}
}

func TestMarketplaceTemplateScopesRepresentativeRunnerRoles(t *testing.T) {
	out, err := ToMarketplaceTemplate(representativeAppTemplate(t), []MarketplaceIdentity{
		{Sentinel: scopeInstall, SecretKey: "install_id"},
		{Sentinel: "mpphonehome00000000000000a", SecretKey: "phone_home_id"},
	}, nil)
	require.NoError(t, err)
	var got map[string]any
	require.NoError(t, json.Unmarshal(out, &got))
	resources := got["Resources"].(map[string]any)

	scanned := 0
	for _, id := range []string{"ProvisionPolicy", "RunnerDeprovisionPolicy", "OperatePolicy"} {
		props := resources[id].(map[string]any)["Properties"].(map[string]any)
		for _, raw := range props["PolicyDocument"].(map[string]any)["Statement"].([]any) {
			stmt := raw.(map[string]any)
			encoded := canonicalJSONKey(stmt)
			require.NotContains(t, encoded, "iam::*:", "wildcard account in %s", encoded)
			for _, r := range extractAnyList(stmt["Resource"]) {
				pattern, _, ok := extractARNPattern(r)
				if ok {
					require.NotEqual(t, "*", splitARN(pattern, 6)[4], "wildcard account in %s", encoded)
				}
			}
			for _, action := range extractStringList(stmt["Action"]) {
				scanned++
				if isReadAction(action) {
					continue
				}
				for _, r := range extractAnyList(stmt["Resource"]) {
					if s, ok := r.(string); !ok || s != "*" {
						continue
					}
					cond := canonicalJSONKey(stmt["Condition"])
					require.True(t, strings.Contains(cond, "${MarketplaceInstallId}") || strings.Contains(cond, "CreateAction"),
						"%s on * in %s is not pinned to the install", action, id)
				}
			}
		}
	}
	require.Greater(t, scanned, 100)

	boundary := resources[workloadBoundaryID].(map[string]any)
	n, err := renderedPolicyDocumentLength(boundary)
	require.NoError(t, err)
	t.Logf("worst-case rendered boundary length = %d / %d", n, maxManagedPolicyChars)
	require.LessOrEqual(t, n, maxManagedPolicyChars)
	for _, st := range boundaryAllows(t, boundary) {
		if st["Resource"] != "*" || st["Condition"] != nil {
			continue
		}
		for _, action := range extractStringList(st["Action"]) {
			require.True(t, isReadAction(action), "boundary grants %s on * without a condition", action)
		}
	}
	requireNoUnpinnedPolicyAttach(t, resources)
	requireNoTypelessWildcardARN(t, boundary)
	requireNoSensitiveActionsBesideBroadResources(t, boundary)
}

func TestScopeRunnerRolePoliciesCustomResourceTagDomain(t *testing.T) {
	stmt := map[string]any{"Effect": "Allow", "Action": "lambda:CreateFunction", "Resource": "*"}
	role := runnerRole(stmt)
	role["Properties"].(map[string]any)["Tags"] = []any{map[string]any{"Key": RunnerAssumableTagKey("example.com"), "Value": "true"}}
	resources := map[string]any{"ProvisionRole": role}
	require.NoError(t, scopeRunnerRolePolicies(map[string]any{}, resources, scopeInstall, "example.com"))

	stmts := inlineStatements(t, resources["ProvisionRole"].(map[string]any))
	require.NotEmpty(t, stmts)
	encoded, err := json.Marshal(stmts)
	require.NoError(t, err)
	require.Contains(t, string(encoded), "aws:RequestTag/install.example.com/id")
	require.NotContains(t, string(encoded), "install.nuon.co/id")
}

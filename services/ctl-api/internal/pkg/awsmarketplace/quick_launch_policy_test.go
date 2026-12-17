package awsmarketplace

import (
	"encoding/json"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const maxIAMPolicyChars = 6144

type policyStatement struct {
	Effect    string
	Action    any
	Resource  any
	Condition map[string]any
}

func stringList(v any) []string {
	switch s := v.(type) {
	case string:
		return []string{s}
	case []any:
		out := make([]string, 0, len(s))
		for _, item := range s {
			if str, ok := item.(string); ok {
				out = append(out, str)
			}
		}
		return out
	}
	return nil
}

func iamMatch(pattern, value string) bool {
	expr := strings.NewReplacer(`\*`, ".*", `\?`, ".").Replace(regexp.QuoteMeta(pattern))
	return regexp.MustCompile("^" + expr + "$").MatchString(value)
}

func policyAllows(statements []policyStatement, action, resource string) bool {
	for _, st := range statements {
		if st.Effect != "Allow" {
			continue
		}
		actionOK := false
		for _, a := range stringList(st.Action) {
			if iamMatch(strings.ToLower(a), strings.ToLower(action)) {
				actionOK = true
				break
			}
		}
		if !actionOK {
			continue
		}
		for _, r := range stringList(st.Resource) {
			if iamMatch(r, resource) {
				return true
			}
		}
	}
	return false
}

func TestQuickLaunchPolicySize(t *testing.T) {
	assert.True(t, json.Valid([]byte(quickLaunchPolicy)))
	assert.LessOrEqual(t, len(quickLaunchPolicy), maxIAMPolicyChars)
}

func TestQuickLaunchPolicyCoversInstallStack(t *testing.T) {
	var policy struct{ Statement []policyStatement }
	require.NoError(t, json.Unmarshal([]byte(quickLaunchPolicy), &policy))

	const (
		region  = "us-east-1"
		account = "111111111111"
		install = "inlabc123def456ghi789jkl0"
		runner  = "runabc123def456ghi789jkl0"
	)
	stackNames := []string{"nuon-install", "nuon-install-1a2b3c4d", "acme-prod"}

	cases := map[string]string{
		"eks:CreateAccessEntry":                      "arn:aws:eks:" + region + ":" + account + ":access-entry/acme-cluster/role/" + account + "/" + install + "-maintenance/abc",
		"eks:AssociateAccessPolicy":                  "arn:aws:eks:" + region + ":" + account + ":access-entry/acme-cluster/role/" + account + "/" + install + "-maintenance/abc",
		"eks:TagResource":                            "arn:aws:eks:" + region + ":" + account + ":access-entry/acme-cluster/role/" + account + "/" + install + "-maintenance/abc",
		"ec2:CreateManagedPrefixList":                "*",
		"ec2:ModifyManagedPrefixList":                "*",
		"ec2:GetManagedPrefixListEntries":            "*",
		"ec2:AuthorizeSecurityGroupIngress":          "*",
		"elasticloadbalancing:CreateLoadBalancer":    "*",
		"elasticloadbalancing:CreateTargetGroup":     "*",
		"elasticloadbalancing:CreateListener":        "*",
		"secretsmanager:GetRandomPassword":           "*",
		"secretsmanager:CreateSecret":                "arn:aws:secretsmanager:" + region + ":" + account + ":secret:" + install + "/db_password-AbCdEf",
		"secretsmanager:PutSecretValue":              "arn:aws:secretsmanager:" + region + ":" + account + ":secret:" + install + "/db_password-AbCdEf",
		"secretsmanager:TagResource":                 "arn:aws:secretsmanager:" + region + ":" + account + ":secret:nuon/" + install + "/telemetry-export-config-AbCdEf",
		"lambda:CreateFunction":                      "arn:aws:lambda:" + region + ":" + account + ":function:" + install + "-subnet-validator",
		"iam:CreateRole":                             "arn:aws:iam::" + account + ":role/" + install + "-phone-home",
		"iam:PutRolePolicy":                          "arn:aws:iam::" + account + ":role/" + runner + "-runner-instance",
		"iam:AttachRolePolicy":                       "arn:aws:iam::" + account + ":role/" + runner + "-runner-instance",
		"iam:UpdateAssumeRolePolicy":                 "arn:aws:iam::" + account + ":role/" + install + "-provision",
		"logs:DescribeLogGroups":                     "*",
		"logs:ListTagsForResource":                   "arn:aws:logs:" + region + ":" + account + ":log-group:runner-" + runner,
		"logs:PutRetentionPolicy":                    "arn:aws:logs:" + region + ":" + account + ":log-group:runner-" + runner,
		"logs:DeleteLogGroup":                        "arn:aws:logs:" + region + ":" + account + ":log-group:runner-" + runner + ":*",
		"iam:CreatePolicy":                           "arn:aws:iam::" + account + ":policy/" + install + "-alb-create",
		"logs:CreateLogGroup":                        "arn:aws:logs:" + region + ":" + account + ":log-group:runner-" + runner,
		"logs:CreateLogStream":                       "arn:aws:logs:" + region + ":" + account + ":log-group:runner-" + runner + ":log-stream:runner-" + runner,
		"iam:CreateServiceLinkedRole":                "arn:aws:iam::" + account + ":role/aws-service-role/elasticloadbalancing.amazonaws.com/AWSServiceRoleForElasticLoadBalancing",
		"route53resolver:AssociateFirewallRuleGroup": "*",
		"route53:ListQueryLoggingConfigs":            "arn:aws:route53:::hostedzone/Z0123456789ABC",
		"route53:ListResourceRecordSets":             "arn:aws:route53:::hostedzone/Z0123456789ABC",
		"route53:ChangeResourceRecordSets":           "arn:aws:route53:::hostedzone/Z0123456789ABC",
		"rds:CreateDBSubnetGroup":                    "arn:aws:rds:" + region + ":" + account + ":subgrp:" + install + "-rds",
		"ec2:CreateNetworkAclEntry":                  "*",
		"ec2:ReplaceNetworkAclAssociation":           "*",
		"ec2:CreateVpcEndpoint":                      "*",
		"lambda:CreateNetworkConnector":              "arn:aws:lambda:" + region + ":" + account + ":network-connector:" + install + "-egress",
		"lambda:TagResource":                         "arn:aws:lambda:" + region + ":" + account + ":network-connector:nc-0123",
	}
	stackGUID := "0f1e2d3c-4b5a-6978-8796-a5b4c3d2e1f0"
	cases["lambda:CreateFunction|setup-guard"] = "arn:aws:lambda:" + region + ":" + account + ":function:nuon-setup-guard-" + stackGUID
	cases["lambda:InvokeFunction|deprovision"] = "arn:aws:lambda:" + region + ":" + account + ":function:nuon-deprovision-" + stackGUID
	cases["iam:CreateRole|setup-guard"] = "arn:aws:iam::" + account + ":role/nuon-setup-guard-" + stackGUID
	cases["iam:PassRole|deprovision"] = "arn:aws:iam::" + account + ":role/nuon-deprovision-" + stackGUID
	cases["lambda:CreateFunction|identity-snapshot"] = "arn:aws:lambda:" + region + ":" + account + ":function:nuon-setup-guard-" + stackGUID + "-identity"
	cases["iam:CreateRole|identity-snapshot"] = "arn:aws:iam::" + account + ":role/nuon-setup-guard-" + stackGUID + "-identity"
	cases["iam:PassRole|identity-snapshot"] = "arn:aws:iam::" + account + ":role/nuon-setup-guard-" + stackGUID + "-identity"
	cases["secretsmanager:GetSecretValue|identity-snapshot"] = "arn:aws:secretsmanager:" + region + ":" + account + ":secret:nuon/" + install + "/stack-identity-" + stackGUID + "-AbCdEf"
	cases["iam:CreateRole|unnamed-role"] = "arn:aws:iam::" + account + ":role/" + install + "-" + strings.Repeat("A", 64-len(install)-1)
	cases["iam:PassRole|unnamed-role"] = "arn:aws:iam::" + account + ":role/" + install + "-WorkerRole"
	for _, stack := range stackNames {
		cases["cloudformation:CreateStack|"+stack] = "arn:aws:cloudformation:" + region + ":" + account + ":stack/" + stack + "/0f1e2d3c"
		cases["cloudformation:CreateStack|"+stack+"-nested"] = "arn:aws:cloudformation:" + region + ":" + account + ":stack/" + stack + "-VPC-1ABCDEFGHIJK/0f1e2d3c"
		cases["lambda:CreateFunction|"+stack+"-phone-home"] = "arn:aws:lambda:" + region + ":" + account + ":function:" + stack + "-RunnerPhoneHome-AbCdEfGhIjKl"
		cases["iam:CreatePolicy|"+stack] = "arn:aws:iam::" + account + ":policy/" + stack + "-workload-boundary"
		cases["iam:CreatePolicy|"+stack+"-declared"] = "arn:aws:iam::" + account + ":policy/" + stack + "-boundary-app"
		cases["iam:CreatePolicy|"+stack+"-guard"] = "arn:aws:iam::" + account + ":policy/" + stack + "-runner-guard"
		cases["iam:CreateInstanceProfile|"+stack] = "arn:aws:iam::" + account + ":instance-profile/" + stack + "-RunnerAutoScalingGroup-1ABCDEFGHIJK--runner-profile"
	}

	for name, resource := range cases {
		t.Run(name, func(t *testing.T) {
			action, _, _ := strings.Cut(name, "|")
			assert.True(t, policyAllows(policy.Statement, action, resource), "%s on %s", action, resource)
		})
	}
}

func TestQuickLaunchPolicyDoesNotCoverUnprefixedRoles(t *testing.T) {
	var policy struct{ Statement []policyStatement }
	require.NoError(t, json.Unmarshal([]byte(quickLaunchPolicy), &policy))

	roles := []string{
		"arn:aws:iam::111111111111:role/acme-break-glass",
		"arn:aws:iam::111111111111:role/nuon-install-RunnerAutoScalingGroup-1ABC-RunnerInstanceRole-XYZ",
	}
	for _, role := range roles {
		for _, action := range []string{"iam:CreateRole", "iam:PassRole", "iam:UpdateAssumeRolePolicy", "iam:PutRolePolicy"} {
			assert.False(t, policyAllows(policy.Statement, action, role), "%s on %s", action, role)
		}
	}
}

func TestQuickLaunchPolicyLimitsRoute53RecordChangesToCAA(t *testing.T) {
	var policy struct{ Statement []policyStatement }
	require.NoError(t, json.Unmarshal([]byte(quickLaunchPolicy), &policy))

	matched := 0
	for _, st := range policy.Statement {
		if st.Effect != "Allow" {
			continue
		}
		for _, a := range stringList(st.Action) {
			if !iamMatch(strings.ToLower(a), "route53:changeresourcerecordsets") {
				continue
			}
			matched++
			assert.Equal(t, []string{"arn:aws:route53:::hostedzone/*"}, stringList(st.Resource))
			assert.Equal(t, map[string]any{
				"ForAllValues:StringEquals": map[string]any{
					"route53:ChangeResourceRecordSetsRecordTypes": []any{"CAA"},
				},
				"Null": map[string]any{
					"route53:ChangeResourceRecordSetsRecordTypes": "false",
				},
			}, st.Condition)
		}
	}
	assert.Equal(t, 1, matched)
}

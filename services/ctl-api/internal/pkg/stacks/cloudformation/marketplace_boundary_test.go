package cloudformation

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func roleWithInlinePolicy(actions []string) map[string]any {
	return map[string]any{
		"Type": "AWS::IAM::Role",
		"Properties": map[string]any{
			"Policies": []any{
				map[string]any{
					"PolicyName": "p",
					"PolicyDocument": map[string]any{
						"Version": "2012-10-17",
						"Statement": []any{
							map[string]any{"Effect": "Allow", "Resource": "*", "Action": actions},
						},
					},
				},
			},
		},
	}
}

func TestAddWorkloadBoundaryAcceptsSmallPolicy(t *testing.T) {
	resources := map[string]any{"Role": roleWithInlinePolicy([]string{"s3:GetObject"})}
	require.NoError(t, addWorkloadBoundary(resources))
	require.Contains(t, resources, "WorkloadPermissionBoundary")
}

func TestAddWorkloadBoundaryRejectsOversizedPolicy(t *testing.T) {
	actions := make([]string, 0, 800)
	for i := 0; i < 800; i++ {
		actions = append(actions, fmt.Sprintf("svc%04d:Mutate%04d", i, i))
	}
	resources := map[string]any{"Role": roleWithInlinePolicy(actions)}
	err := addWorkloadBoundary(resources)
	require.ErrorContains(t, err, "over the 6144 character IAM limit")
	require.NotContains(t, resources, "WorkloadPermissionBoundary")
}

func phoneHomeFixture(installSentinel string) map[string]any {
	return map[string]any{
		"Type": "AWS::Lambda::Function",
		"Properties": map[string]any{
			"Environment": map[string]any{
				"Variables": map[string]any{
					phoneHomeURLEnvVar: "https://api.example.com/v1/installs/" + installSentinel + "/phone-home/phm0000000000000000000000a",
				},
			},
		},
	}
}

func vendorBoundaryTemplate(installSentinel string, boundary map[string]any) map[string]any {
	return map[string]any{
		"AWSTemplateFormatVersion": "2010-09-09",
		"Resources": map[string]any{
			"PhoneHomeFunction": phoneHomeFixture(installSentinel),
			"ProvisionRoleBoundary": map[string]any{
				"Type": "AWS::IAM::ManagedPolicy",
				"Properties": map[string]any{
					"ManagedPolicyName": installSentinel + "-provision-boundary",
					"PolicyDocument": map[string]any{
						"Version":   "2012-10-17",
						"Statement": []any{boundary},
					},
				},
			},
			"AttachedManagedPolicy": map[string]any{
				"Type": "AWS::IAM::ManagedPolicy",
				"Properties": map[string]any{
					"ManagedPolicyName": installSentinel + "-s3-read",
					"PolicyDocument": map[string]any{
						"Version": "2012-10-17",
						"Statement": []any{
							map[string]any{
								"Effect":   "Allow",
								"Action":   []any{"s3:GetObject", "s3:ListBucket"},
								"Resource": "arn:aws:s3:::acme-" + installSentinel + "-bucket",
							},
						},
					},
				},
			},
			"ProvisionRole": map[string]any{
				"Type": "AWS::IAM::Role",
				"Properties": map[string]any{
					"RoleName":            installSentinel + "-provision",
					"PermissionsBoundary": map[string]any{"Ref": "ProvisionRoleBoundary"},
					"ManagedPolicyArns": []any{
						map[string]any{"Ref": "AttachedManagedPolicy"},
					},
					"AssumeRolePolicyDocument": map[string]any{
						"Version":   "2012-10-17",
						"Statement": []any{},
					},
				},
			},
		},
	}
}

func compileVendorBoundaryTemplate(t *testing.T, tpl map[string]any) ([]byte, error) {
	t.Helper()
	raw, err := json.Marshal(tpl)
	require.NoError(t, err)
	return ToMarketplaceTemplate(raw, []MarketplaceIdentity{
		{Sentinel: "mpinstall0000000000000000a", SecretKey: "install_id"},
	}, nil)
}

func TestStripSupersededRoleBoundaries(t *testing.T) {
	const installSentinel = "mpinstall0000000000000000a"
	tpl := vendorBoundaryTemplate(installSentinel, map[string]any{"Effect": "Allow", "Action": "*", "Resource": "*"})

	out, err := compileVendorBoundaryTemplate(t, tpl)
	require.NoError(t, err)

	var got map[string]any
	require.NoError(t, json.Unmarshal(out, &got))
	resources := got["Resources"].(map[string]any)

	require.NotContains(t, resources, "ProvisionRoleBoundary")
	require.Contains(t, resources, "AttachedManagedPolicy")
	require.Contains(t, resources, "WorkloadPermissionBoundary")

	roleProps := resources["ProvisionRole"].(map[string]any)["Properties"].(map[string]any)
	require.Equal(t, map[string]any{"Ref": "WorkloadPermissionBoundary"}, roleProps["PermissionsBoundary"])
}

func TestRejectsVendorBoundaryNarrowerThanEverything(t *testing.T) {
	const installSentinel = "mpinstall0000000000000000a"
	narrow := map[string]map[string]any{
		"service actions": {"Effect": "Allow", "Action": []any{"ec2:*", "eks:*", "iam:*"}, "Resource": "*"},
		"scoped resource": {"Effect": "Allow", "Action": "*", "Resource": "arn:aws:s3:::acme-bucket"},
		"conditioned": {
			"Effect": "Allow", "Action": "*", "Resource": "*",
			"Condition": map[string]any{"StringEquals": map[string]any{"aws:RequestedRegion": "us-east-1"}},
		},
	}
	for name, boundary := range narrow {
		t.Run(name, func(t *testing.T) {
			_, err := compileVendorBoundaryTemplate(t, vendorBoundaryTemplate(installSentinel, boundary))
			require.ErrorContains(t, err, "ProvisionRoleBoundary is narrower than every action on every resource")
		})
	}

	t.Run("literal boundary ARN", func(t *testing.T) {
		tpl := vendorBoundaryTemplate(installSentinel, map[string]any{"Effect": "Allow", "Action": "*", "Resource": "*"})
		role := tpl["Resources"].(map[string]any)["ProvisionRole"].(map[string]any)["Properties"].(map[string]any)
		role["PermissionsBoundary"] = "arn:aws:iam::123456789012:policy/acme-boundary"
		_, err := compileVendorBoundaryTemplate(t, tpl)
		require.ErrorContains(t, err, "permissions boundary that is not a managed policy in this template")
	})

	t.Run("boundary from a parameter", func(t *testing.T) {
		tpl := vendorBoundaryTemplate(installSentinel, map[string]any{"Effect": "Allow", "Action": "*", "Resource": "*"})
		role := tpl["Resources"].(map[string]any)["ProvisionRole"].(map[string]any)["Properties"].(map[string]any)
		role["PermissionsBoundary"] = map[string]any{"Ref": "BoundaryArnParam"}
		_, err := compileVendorBoundaryTemplate(t, tpl)
		require.ErrorContains(t, err, "permissions boundary BoundaryArnParam is not a managed policy in this template")
	})
}

func TestBoundaryIncludesConditionalRolesAndManagedPolicies(t *testing.T) {
	const installSentinel = "mpinstall0000000000000000a"
	tpl := map[string]any{
		"AWSTemplateFormatVersion": "2010-09-09",
		"Resources": map[string]any{
			"PhoneHomeFunction": phoneHomeFixture(installSentinel),
			"CondNamedPolicy": map[string]any{
				"Type": "AWS::IAM::ManagedPolicy",
				"Properties": map[string]any{
					"ManagedPolicyName": installSentinel + "-cond-named",
					"PolicyDocument": map[string]any{
						"Version": "2012-10-17",
						"Statement": []any{
							map[string]any{
								"Effect":   "Allow",
								"Action":   []any{"sqs:SendMessage"},
								"Resource": "arn:aws:sqs:*:*:" + installSentinel + "-queue",
							},
						},
					},
				},
			},
			"SharedRolePolicy": map[string]any{
				"Type":      "AWS::IAM::Policy",
				"Condition": "SharedRolePolicyAnyRoleEnabled",
				"Properties": map[string]any{
					"PolicyName": installSentinel + "-shared",
					"Roles": []any{
						map[string]any{"Fn::If": []any{"EnableDeprovision", map[string]any{"Ref": "DeprovisionRole"}, map[string]any{"Ref": "AWS::NoValue"}}},
						map[string]any{"Fn::If": []any{"EnableProvision", map[string]any{"Ref": "ProvisionRole"}, map[string]any{"Ref": "AWS::NoValue"}}},
					},
					"PolicyDocument": map[string]any{
						"Version": "2012-10-17",
						"Statement": []any{
							map[string]any{
								"Effect":   "Allow",
								"Action":   []any{"route53:CreateHostedZone"},
								"Resource": "*",
							},
						},
					},
				},
			},
			"ProvisionRole": map[string]any{
				"Type": "AWS::IAM::Role",
				"Properties": map[string]any{
					"RoleName": installSentinel + "-provision",
					"ManagedPolicyArns": []any{
						map[string]any{"Fn::If": []any{"EnableCond", map[string]any{"Ref": "CondNamedPolicy"}, map[string]any{"Ref": "AWS::NoValue"}}},
					},
					"AssumeRolePolicyDocument": map[string]any{
						"Version":   "2012-10-17",
						"Statement": []any{},
					},
				},
			},
		},
	}

	raw, err := json.Marshal(tpl)
	require.NoError(t, err)

	out, err := ToMarketplaceTemplate(raw, []MarketplaceIdentity{
		{Sentinel: installSentinel, SecretKey: "install_id"},
	}, nil)
	require.NoError(t, err)

	var got map[string]any
	require.NoError(t, json.Unmarshal(out, &got))
	boundary := got["Resources"].(map[string]any)["WorkloadPermissionBoundary"].(map[string]any)
	stmts := boundary["Properties"].(map[string]any)["PolicyDocument"].(map[string]any)["Statement"].([]any)

	actions := map[string]bool{}
	for _, rawStmt := range stmts {
		st := rawStmt.(map[string]any)
		if st["Effect"] != "Allow" {
			continue
		}
		for _, a := range extractStringList(st["Action"]) {
			actions[a] = true
		}
	}
	require.True(t, actions["route53:CreateHostedZone"], "shared AWS::IAM::Policy behind Fn::If must be included in WorkloadPermissionBoundary")
	require.True(t, actions["sqs:SendMessage"], "conditional ManagedPolicyArn behind Fn::If must be included in WorkloadPermissionBoundary")
}

func TestCompactsEnterpriseScalePoliciesUnderIAMLimit(t *testing.T) {
	const installSentinel = "mpinstall0000000000000000a"
	tagCond := map[string]any{
		"StringEquals": map[string]any{
			"aws:ResourceTag/install.nuon.co/id": installSentinel,
		},
	}
	reqTagCond := map[string]any{
		"StringEquals": map[string]any{
			"aws:RequestTag/install.nuon.co/id": installSentinel,
		},
	}
	strictTagCond := map[string]any{
		"StringEquals": map[string]any{
			"aws:ResourceTag/install.nuon.co/id": installSentinel,
			"aws:ResourceTag/component":          "api",
		},
	}

	var statements []any
	for _, svc := range []string{"ec2", "eks", "rds", "elasticloadbalancing", "autoscaling", "acm", "kms", "logs", "events", "sqs", "dynamodb", "ecr", "lambda", "cloudwatch"} {
		var reads []any
		for i := 0; i < 6; i++ {
			reads = append(reads,
				fmt.Sprintf("%s:DescribeResource%d", svc, i),
				fmt.Sprintf("%s:ListResource%d", svc, i),
				fmt.Sprintf("%s:GetResource%d", svc, i),
			)
		}
		statements = append(statements, map[string]any{
			"Sid":      "Read" + svc,
			"Effect":   "Allow",
			"Action":   reads,
			"Resource": "*",
		})
	}

	for _, bucket := range []string{"apps", "assets", "logs", "backups", "artifacts", "uploads"} {
		statements = append(statements, map[string]any{
			"Effect": "Allow",
			"Action": []any{"s3:CreateBucket", "s3:DeleteBucket", "s3:PutObject", "s3:GetObject", "s3:DeleteObject", "s3:PutBucketEncryption", "s3:PutBucketTagging"},
			"Resource": []any{
				"arn:aws:s3:::acme-" + installSentinel + "-" + bucket,
				"arn:aws:s3:::acme-" + installSentinel + "-" + bucket + "/*",
			},
		})
	}

	for _, tbl := range []string{"sessions", "jobs", "events", "locks", "audit"} {
		statements = append(statements, map[string]any{
			"Effect":   "Allow",
			"Action":   []any{"dynamodb:CreateTable", "dynamodb:DeleteTable", "dynamodb:UpdateTable", "dynamodb:PutItem", "dynamodb:GetItem", "dynamodb:Query"},
			"Resource": "arn:aws:dynamodb:us-east-1:123456789012:table/acme-" + installSentinel + "-" + tbl,
		})
	}

	for _, svc := range []string{"ec2", "eks", "rds", "elasticloadbalancing", "kms", "secretsmanager", "lambda", "sqs", "events"} {
		var writes []any
		for i := 0; i < 8; i++ {
			writes = append(writes, fmt.Sprintf("%s:CreateThing%d", svc, i), fmt.Sprintf("%s:DeleteThing%d", svc, i), fmt.Sprintf("%s:UpdateThing%d", svc, i))
		}
		statements = append(statements,
			map[string]any{"Effect": "Allow", "Action": writes, "Resource": "*", "Condition": tagCond},
			map[string]any{"Effect": "Allow", "Action": writes[:3], "Resource": "*", "Condition": reqTagCond},
			map[string]any{"Effect": "Allow", "Action": writes[:4], "Resource": "*", "Condition": strictTagCond},
		)
	}

	for _, passedSvc := range []string{"eks.amazonaws.com", "ec2.amazonaws.com", "lambda.amazonaws.com", "rds.amazonaws.com"} {
		statements = append(statements, map[string]any{
			"Effect":   "Allow",
			"Action":   "iam:PassRole",
			"Resource": "arn:aws:iam::123456789012:role/" + installSentinel + "-" + strings.Split(passedSvc, ".")[0],
			"Condition": map[string]any{
				"StringEquals": map[string]any{"iam:PassedToService": passedSvc},
			},
		})
	}

	statements = append(statements, map[string]any{
		"Effect": "Allow",
		"Action": []any{"iam:CreateRole", "iam:DeleteRole", "iam:AttachRolePolicy", "iam:DetachRolePolicy", "iam:PutRolePolicy", "iam:DeleteRolePolicy", "iam:TagRole"},
		"Resource": []any{
			"arn:aws:iam::123456789012:role/" + installSentinel + "-worker",
			"arn:aws:iam::123456789012:role/ebs-csi-" + installSentinel,
		},
		"Condition": tagCond,
	})

	uncompactedBytes, err := json.Marshal(statements)
	require.NoError(t, err)
	require.Greater(t, len(uncompactedBytes), 15000)

	tpl := map[string]any{
		"AWSTemplateFormatVersion": "2010-09-09",
		"Resources": map[string]any{
			"PhoneHomeFunction": phoneHomeFixture(installSentinel),
			"NamedPolicy": map[string]any{
				"Type": "AWS::IAM::ManagedPolicy",
				"Properties": map[string]any{
					"ManagedPolicyName": installSentinel + "-provision-policy",
					"PolicyDocument": map[string]any{
						"Version":   "2012-10-17",
						"Statement": statements,
					},
				},
			},
			"ProvisionRole": map[string]any{
				"Type": "AWS::IAM::Role",
				"Properties": map[string]any{
					"RoleName": installSentinel + "-provision",
					"ManagedPolicyArns": []any{
						map[string]any{"Ref": "NamedPolicy"},
					},
					"AssumeRolePolicyDocument": map[string]any{
						"Version":   "2012-10-17",
						"Statement": []any{},
					},
				},
			},
		},
	}

	raw, err := json.Marshal(tpl)
	require.NoError(t, err)

	out, err := ToMarketplaceTemplate(raw, []MarketplaceIdentity{
		{Sentinel: installSentinel, SecretKey: "install_id"},
	}, nil)
	require.NoError(t, err)

	var got map[string]any
	require.NoError(t, json.Unmarshal(out, &got))
	boundary := got["Resources"].(map[string]any)["WorkloadPermissionBoundary"].(map[string]any)

	renderedLen, err := renderedPolicyDocumentLength(boundary)
	require.NoError(t, err)
	require.LessOrEqual(t, renderedLen, maxManagedPolicyChars)

	docStmts := boundary["Properties"].(map[string]any)["PolicyDocument"].(map[string]any)["Statement"].([]any)
	denySids := map[string]bool{}
	for _, rawStmt := range docStmts {
		st := rawStmt.(map[string]any)
		if st["Effect"] == "Deny" {
			denySids[fmt.Sprint(st["Sid"])] = true
			continue
		}
		if res, ok := st["Resource"].(string); ok && res == "*" && st["Condition"] == nil {
			for _, a := range extractStringList(st["Action"]) {
				require.NotEqual(t, "iam:*", a)
				require.False(t, strings.HasSuffix(a, ":*"), "unexpected full service wildcard %s on unconditioned *", a)
			}
		}
	}
	require.True(t, denySids["DenyRoleWithoutBoundary"])
	require.True(t, denySids["DenyRunnerAndBoundaryChanges"])
	requireNoUnpinnedPolicyAttach(t, got["Resources"].(map[string]any))
	requireNoDependencyCycle(t, got["Resources"].(map[string]any))
	requireNoTypelessWildcardARN(t, boundary)
	requireNoSensitiveActionsBesideBroadResources(t, boundary)
}

func renderRehearsalTemplate(raw, installSentinel string) string {
	return strings.NewReplacer(
		"{{ .nuon.install.id }}", installSentinel,
		"{{.nuon.install.id}}", installSentinel,
		"{{ .nuon.install.inputs.root_domain }}", "mpinputrootdomain000000000a",
		"{{ .nuon.cloud_account.aws.region }}", "us-east-1",
		"{{ .nuon.install_stack.outputs.region }}", "us-east-1",
		"{{ .nuon.install_stack.outputs.account_id }}", "123456789012",
	).Replace(raw)
}

func TestRehearsalPolicyCorpusWhenProvided(t *testing.T) {
	glob := os.Getenv("NUON_REHEARSAL_POLICY_GLOB")
	if glob == "" {
		t.Skip("NUON_REHEARSAL_POLICY_GLOB not set")
	}
	const sentinel = "mpinstall0000000000000000a"
	files, err := filepath.Glob(glob)
	require.NoError(t, err)
	require.NotEmpty(t, files)

	resources := map[string]any{
		"PhoneHomeFunction": phoneHomeFixture(sentinel),
	}
	var managedArns []any
	for i, f := range files {
		raw, err := os.ReadFile(f)
		require.NoError(t, err)
		rendered := renderRehearsalTemplate(string(raw), sentinel)
		var doc map[string]any
		require.NoError(t, json.Unmarshal([]byte(rendered), &doc), f)
		lid := fmt.Sprintf("Policy%02d", i)
		resources[lid] = map[string]any{
			"Type": "AWS::IAM::ManagedPolicy",
			"Properties": map[string]any{
				"ManagedPolicyName": fmt.Sprintf("%s-p%02d", sentinel, i),
				"PolicyDocument":    doc,
			},
		}
		managedArns = append(managedArns, map[string]any{"Ref": lid})
	}
	resources["ProvisionRole"] = map[string]any{
		"Type": "AWS::IAM::Role",
		"Properties": map[string]any{
			"RoleName":          sentinel + "-provision",
			"ManagedPolicyArns": managedArns,
			"AssumeRolePolicyDocument": map[string]any{
				"Version":   "2012-10-17",
				"Statement": []any{},
			},
		},
	}
	tplBytes, err := json.Marshal(map[string]any{
		"AWSTemplateFormatVersion": "2010-09-09",
		"Resources":                resources,
	})
	require.NoError(t, err)
	out, err := ToMarketplaceTemplate(tplBytes, []MarketplaceIdentity{
		{Sentinel: sentinel, SecretKey: "install_id"},
		{Sentinel: "phm0000000000000000000000a", SecretKey: "phone_home_id"},
		{Sentinel: "mpinputrootdomain000000000a", SecretKey: MarketplaceInputSecretKey("root_domain")},
	}, nil)
	require.NoError(t, err)

	var got map[string]any
	require.NoError(t, json.Unmarshal(out, &got))
	boundary := got["Resources"].(map[string]any)["WorkloadPermissionBoundary"].(map[string]any)
	renderedLen, err := renderedPolicyDocumentLength(boundary)
	require.NoError(t, err)
	t.Logf("Loaded %d policy files; worst-case rendered boundary length = %d / %d", len(files), renderedLen, maxManagedPolicyChars)
	require.LessOrEqual(t, renderedLen, maxManagedPolicyChars)
	requireNoUnpinnedPolicyAttach(t, got["Resources"].(map[string]any))
	requireNoTypelessWildcardARN(t, boundary)
	requireNoSensitiveActionsBesideBroadResources(t, boundary)
}

package cloudformation

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/nuonco/nuon/pkg/appbundle"

	"github.com/stretchr/testify/require"
)

// requireNoUnpinnedPolicyAttach mirrors the AWS Marketplace template scan: every allow
// statement that can attach or put a policy must pin it with iam:PolicyARN or
// iam:PermissionsBoundary.
func requireNoUnpinnedPolicyAttach(t *testing.T, resources map[string]any) {
	t.Helper()
	var docs []any
	for _, raw := range resources {
		rsrc, _ := raw.(map[string]any)
		props, _ := rsrc["Properties"].(map[string]any)
		switch rsrc["Type"] {
		case "AWS::IAM::Role":
			policies, _ := props["Policies"].([]any)
			for _, p := range policies {
				docs = append(docs, p.(map[string]any)["PolicyDocument"])
			}
		case "AWS::IAM::Policy", "AWS::IAM::ManagedPolicy":
			docs = append(docs, props["PolicyDocument"])
		}
	}
	for _, d := range docs {
		for _, raw := range d.(map[string]any)["Statement"].([]any) {
			stmt := raw.(map[string]any)
			if stmt["Effect"] != "Allow" || hasAttachScopingCondition(stmt) {
				continue
			}
			for _, a := range extractStringList(stmt["Action"]) {
				for _, flagged := range append(append([]string{}, unboundableAttachActions...), boundedAttachActions...) {
					require.False(t, actionPatternMatches(a, flagged), "unpinned %s in %v", a, stmt)
				}
			}
		}
	}
}

// requireNoTypelessWildcardARN fails on resources such as arn:aws:ec2:*:*:*, which the
// Marketplace scan treats as unscoped.
func requireNoTypelessWildcardARN(t *testing.T, boundary map[string]any) {
	t.Helper()
	stmts := boundary["Properties"].(map[string]any)["PolicyDocument"].(map[string]any)["Statement"].([]any)
	for _, raw := range stmts {
		for _, r := range extractAnyList(raw.(map[string]any)["Resource"]) {
			pat, _, ok := extractARNPattern(r)
			if !ok {
				continue
			}
			parts := strings.SplitN(pat, ":", 6)
			require.False(t, len(parts) == 6 && parts[5] == "*", "typeless wildcard resource %s", pat)
		}
	}
}

// marketplaceScanSensitiveActions are write actions the AWS Marketplace template scan has
// reported as unscoped. The scan judges every action in a statement against the broadest
// resource in that statement.
var marketplaceScanSensitiveActions = []string{
	"dynamodb:DeleteItem", "dynamodb:DeleteTable", "dynamodb:PutItem",
	"ec2:DeleteVolume", "ec2:TerminateInstances",
	"logs:DeleteLogGroup", "logs:DeleteLogStream",
	"s3:DeleteBucket", "s3:DeleteObject", "s3:PutBucketPolicy", "s3:PutObject", "s3:PutLifecycleConfiguration",
	"secretsmanager:DeleteSecret", "secretsmanager:PutSecretValue", "secretsmanager:UpdateSecret",
	"sqs:CreateQueue", "sqs:DeleteQueue", "sqs:PurgeQueue", "sqs:SendMessage", "sqs:SetQueueAttributes",
}

func requireNoSensitiveActionsBesideBroadResources(t *testing.T, boundary map[string]any) {
	t.Helper()
	stmts := boundary["Properties"].(map[string]any)["PolicyDocument"].(map[string]any)["Statement"].([]any)
	for _, raw := range stmts {
		stmt := raw.(map[string]any)
		if stmt["Effect"] != "Allow" || stmt["Condition"] != nil {
			continue
		}
		broad := ""
		for _, r := range extractAnyList(stmt["Resource"]) {
			if s, ok := r.(string); ok && s == "*" {
				broad = s
				break
			}
			if pat, _, ok := extractARNPattern(r); ok && !isNamedResource(r) {
				broad = pat
				break
			}
		}
		if broad == "" {
			continue
		}
		for _, a := range extractStringList(stmt["Action"]) {
			for _, sensitive := range marketplaceScanSensitiveActions {
				require.False(t, actionPatternMatches(a, sensitive), "%s grants %s beside %s", a, sensitive, broad)
			}
		}
	}
}

func compile(t *testing.T, resources map[string]any) map[string]any {
	t.Helper()
	raw, err := json.Marshal(map[string]any{"AWSTemplateFormatVersion": "2010-09-09", "Resources": resources})
	require.NoError(t, err)
	out, err := ToMarketplaceTemplate(raw, []MarketplaceIdentity{{Sentinel: "mpinstall0000000000000000a", SecretKey: "install_id"}}, nil)
	require.NoError(t, err)
	var got map[string]any
	require.NoError(t, json.Unmarshal(out, &got))
	return got["Resources"].(map[string]any)
}

func TestPinsPolicyAttachGrantsToWorkloadBoundary(t *testing.T) {
	roleARN := "arn:aws:iam::*:role/mpinstall0000000000000000a-*"
	resources := map[string]any{
		"PhoneHomeFunction": phoneHomeFixture("mpinstall0000000000000000a"),
		"ProvisionRole": map[string]any{
			"Type": "AWS::IAM::Role",
			"Properties": map[string]any{
				"RoleName": "mpinstall0000000000000000a-provision",
				"Policies": []any{map[string]any{
					"PolicyName": "p",
					"PolicyDocument": map[string]any{
						"Version": "2012-10-17",
						"Statement": []any{
							map[string]any{
								"Sid":      "Roles",
								"Effect":   "Allow",
								"Action":   []any{"iam:CreateRole", "iam:AttachRolePolicy", "iam:PutRolePolicy"},
								"Resource": roleARN,
								"Condition": map[string]any{
									"StringEquals": map[string]any{"aws:ResourceTag/team": "acme"},
								},
							},
							map[string]any{
								"Effect":   "Allow",
								"Action":   "iam:AttachRolePolicy",
								"Resource": roleARN,
								"Condition": map[string]any{
									"ArnLike": map[string]any{"iam:PolicyARN": "arn:aws:iam::*:policy/acme-*"},
								},
							},
						},
					},
				}},
			},
		},
	}

	got := compile(t, resources)
	requireNoUnpinnedPolicyAttach(t, got)

	stmts := got["ProvisionRole"].(map[string]any)["Properties"].(map[string]any)["Policies"].([]any)[0].(map[string]any)["PolicyDocument"].(map[string]any)["Statement"].([]any)
	require.Len(t, stmts, 3)

	rest := stmts[0].(map[string]any)
	require.Equal(t, "Roles", rest["Sid"])
	require.Equal(t, "iam:CreateRole", rest["Action"])

	pinned := stmts[1].(map[string]any)
	require.Equal(t, "RolesBounded", pinned["Sid"])
	require.Equal(t, []any{"iam:AttachRolePolicy", "iam:PutRolePolicy"}, pinned["Action"])
	eq := pinned["Condition"].(map[string]any)["StringEquals"].(map[string]any)
	require.Equal(t, "acme", eq["aws:ResourceTag/team"])
	require.Equal(t, workloadBoundaryARN(), eq["iam:PermissionsBoundary"])

	untouched := stmts[2].(map[string]any)
	require.NotContains(t, untouched["Condition"].(map[string]any), "StringEquals")

	boundary := got[workloadBoundaryID].(map[string]any)
	requireNoTypelessWildcardARN(t, boundary)
	var folded map[string]any
	for _, raw := range boundary["Properties"].(map[string]any)["PolicyDocument"].(map[string]any)["Statement"].([]any) {
		st := raw.(map[string]any)
		if st["Effect"] != "Allow" {
			continue
		}
		if cond, ok := st["Condition"].(map[string]any); ok {
			if eq, ok := cond["StringEquals"].(map[string]any); ok && eq["iam:PermissionsBoundary"] != nil {
				folded = st
			}
		}
	}
	require.NotNil(t, folded)
	require.Equal(t, []string{"iam:AttachRolePolicy", "iam:PutRolePolicy"}, extractStringList(folded["Action"]))
}

func TestRejectsUnpinnablePolicyAttachGrants(t *testing.T) {
	for name, action := range map[string]string{
		"group attach":     "iam:AttachGroupPolicy",
		"group put":        "iam:PutGroupPolicy",
		"service wildcard": "iam:*",
		"verb wildcard":    "iam:Attach*",
	} {
		t.Run(name, func(t *testing.T) {
			raw, err := json.Marshal(map[string]any{"Resources": map[string]any{
				"PhoneHomeFunction": phoneHomeFixture("mpinstall0000000000000000a"),
				"Role":              roleWithInlinePolicy([]string{action}),
			}})
			require.NoError(t, err)
			_, err = ToMarketplaceTemplate(raw, []MarketplaceIdentity{{Sentinel: "mpinstall0000000000000000a", SecretKey: "install_id"}}, nil)
			require.ErrorContains(t, err, action)
		})
	}
}

func TestBoundaryKeepsResourceTypesOnWildcardARNs(t *testing.T) {
	resources := map[string]any{
		"Role": map[string]any{
			"Type": "AWS::IAM::Role",
			"Properties": map[string]any{
				"Policies": []any{map[string]any{
					"PolicyName": "p",
					"PolicyDocument": map[string]any{
						"Version": "2012-10-17",
						"Statement": []any{
							map[string]any{"Effect": "Allow", "Action": "ec2:TerminateInstances", "Resource": "arn:aws:ec2:*:*:instance/*"},
							map[string]any{"Effect": "Allow", "Action": "ec2:DeleteVolume", "Resource": "arn:aws:ec2:*:*:volume/*"},
						},
					},
				}},
			},
		},
	}
	require.NoError(t, addWorkloadBoundary(resources))
	boundary := resources[workloadBoundaryID].(map[string]any)
	requireNoTypelessWildcardARN(t, boundary)
	encoded, err := json.Marshal(boundary)
	require.NoError(t, err)
	require.Contains(t, string(encoded), "arn:aws:ec2:*:*:instance/*")
	require.Contains(t, string(encoded), "arn:aws:ec2:*:*:volume/*")
}

func TestBoundaryKeepsSensitiveActionsAwayFromBroadResources(t *testing.T) {
	const id = "mpinstall0000000000000000a"
	installTag := map[string]any{"StringEquals": map[string]any{"aws:ResourceTag/install.acme.example.com/id": id}}
	resources := map[string]any{
		"PhoneHomeFunction": phoneHomeFixture(id),
		"Role": roleWithStatements(
			map[string]any{"Effect": "Allow", "Action": "ec2:TerminateInstances", "Resource": "arn:aws:ec2:*:*:instance/*", "Condition": installTag},
			map[string]any{"Effect": "Allow", "Action": []any{"ec2:CreateFleet", "ec2:RunInstances"}, "Resource": []any{"arn:aws:ec2:*:*:image/*", "arn:aws:ec2:*:*:subnet/*"}},
			map[string]any{"Effect": "Allow", "Action": []any{"s3:DeleteBucket", "s3:PutObject"}, "Resource": "arn:aws:s3:::acme-" + id + "-apps"},
			map[string]any{"Effect": "Allow", "Action": []any{"dynamodb:DeleteTable", "dynamodb:PutItem"}, "Resource": "arn:aws:dynamodb:*:*:table/acme-" + id + "-kv"},
			map[string]any{"Effect": "Allow", "Action": []any{"events:DeleteRule", "events:PutRule"}, "Resource": "arn:aws:events:*:*:rule/Karpenter*"},
			map[string]any{"Effect": "Allow", "Action": "lambda:InvokeFunction", "Resource": "arn:aws:lambda:*:*:function:*"},
			map[string]any{"Effect": "Allow", "Action": "ec2:RunInstances", "Resource": []any{"arn:aws:ec2:*:*:instance/*", "arn:aws:ec2:*:*:volume/*"}, "Condition": map[string]any{"ArnLike": map[string]any{"ec2:LaunchTemplate": "arn:aws:ec2:*:*:launch-template/*"}}},
		),
	}

	boundary := compile(t, resources)[workloadBoundaryID].(map[string]any)
	requireNoSensitiveActionsBesideBroadResources(t, boundary)
	requireNoTypelessWildcardARN(t, boundary)

	var terminate, launch map[string]any
	for _, raw := range boundary["Properties"].(map[string]any)["PolicyDocument"].(map[string]any)["Statement"].([]any) {
		st := raw.(map[string]any)
		actions := extractStringList(st["Action"])
		if actionCoveredByList("ec2:TerminateInstances", actions) {
			terminate = st
		}
		if len(actions) == 1 && actions[0] == "ec2:RunInstances" && st["Condition"] != nil {
			launch = st
		}
	}
	require.NotNil(t, terminate)
	require.Equal(t, "arn:aws:ec2:*:*:instance/*", terminate["Resource"])
	require.Contains(t, terminate["Condition"].(map[string]any)["StringEquals"], "aws:ResourceTag/install.acme.example.com/id")
	require.NotNil(t, launch)
	require.Equal(t, []any{"arn:aws:ec2:*:*:instance/*", "arn:aws:ec2:*:*:volume/*"}, launch["Resource"])
}

func roleWithStatements(statements ...any) map[string]any {
	return map[string]any{
		"Type": "AWS::IAM::Role",
		"Properties": map[string]any{
			"Policies": []any{map[string]any{
				"PolicyName":     "p",
				"PolicyDocument": map[string]any{"Version": "2012-10-17", "Statement": statements},
			}},
		},
	}
}

func TestDropSubsumedStatements(t *testing.T) {
	broad := map[string]any{"Effect": "Allow", "Action": []any{"iam:DetachRolePolicy", "iam:TagRole"}, "Resource": "arn:aws:iam::*:role/*abc*"}
	covered := map[string]any{
		"Effect":    "Allow",
		"Action":    "iam:DetachRolePolicy",
		"Resource":  "arn:aws:iam::*:role/abc-provision",
		"Condition": map[string]any{"ArnEquals": map[string]any{"iam:PolicyARN": "arn:aws:iam::*:policy/x"}},
	}
	wider := map[string]any{"Effect": "Allow", "Action": "iam:DetachRolePolicy", "Resource": "arn:aws:iam::*:role/*"}
	duplicate := map[string]any{"Effect": "Allow", "Action": []any{"iam:DetachRolePolicy", "iam:TagRole"}, "Resource": "arn:aws:iam::*:role/*abc*"}

	out := dropSubsumedStatements([]any{broad, covered, wider, duplicate})
	require.Equal(t, []any{broad, wider}, out)

	require.True(t, wildcardPatternCovers("iam:delete*", "iam:deleterole*"))
	require.False(t, wildcardPatternCovers("iam:deleterole?", "iam:deleterole*"))
	require.False(t, wildcardPatternCovers("arn:aws:s3:::abc*", "arn:aws:s3:::*abc"))
}

func TestNegatedPolicyARNConditionDoesNotPinAttach(t *testing.T) {
	stmt := map[string]any{
		"Effect":    "Allow",
		"Action":    "iam:AttachRolePolicy",
		"Resource":  "*",
		"Condition": map[string]any{"StringNotEquals": map[string]any{"iam:PolicyARN": "arn:aws:iam::aws:policy/AdministratorAccess"}},
	}
	require.False(t, hasAttachScopingCondition(stmt))

	stmt["Condition"] = map[string]any{"ArnLike": map[string]any{"iam:PolicyARN": "arn:aws:iam::*:policy/acme-*"}}
	require.True(t, hasAttachScopingCondition(stmt))
}

func TestStackRegionOutsideResourcesAndOutputs(t *testing.T) {
	region := appbundle.StackRegionPlaceholder
	compileDoc := func(doc map[string]any) (map[string]any, error) {
		doc["Resources"] = map[string]any{"PhoneHomeFunction": phoneHomeFixture("mpinstall0000000000000000a")}
		raw, err := json.Marshal(doc)
		require.NoError(t, err)
		out, err := ToMarketplaceTemplate(raw, nil, nil)
		if err != nil {
			return nil, err
		}
		var got map[string]any
		require.NoError(t, json.Unmarshal(out, &got))
		return got, nil
	}

	got, err := compileDoc(map[string]any{
		"Description": "Acme in " + region,
		"Outputs": map[string]any{"Azs": map[string]any{
			"Description": "Zones in " + region,
			"Value":       map[string]any{"Fn::Join": []any{",", map[string]any{"Fn::GetAZs": region}}},
		}},
	})
	require.NoError(t, err)
	require.Equal(t, "Acme in the stack region", got["Description"])
	out := got["Outputs"].(map[string]any)["Azs"].(map[string]any)
	require.Equal(t, "Zones in the stack region", out["Description"])
	require.Equal(t, map[string]any{"Fn::GetAZs": map[string]any{"Ref": "AWS::Region"}}, out["Value"].(map[string]any)["Fn::Join"].([]any)[1])

	_, err = compileDoc(map[string]any{"Mappings": map[string]any{"M": map[string]any{"k": map[string]any{"v": region}}}})
	require.ErrorContains(t, err, "Mappings references the stack region")
}

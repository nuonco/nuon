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
// iam:PermissionsBoundary, and iam:CreateRole or a put action is only pinned by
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
			policyARN, boundary := attachScopingKeys(stmt)
			if stmt["Effect"] != "Allow" || boundary {
				continue
			}
			flaggedActions := append(append([]string{}, unboundableAttachActions...), boundedAttachActions...)
			if policyARN {
				flaggedActions = policyARNUnpinnedActions
			}
			for _, a := range extractStringList(stmt["Action"]) {
				for _, flagged := range flaggedActions {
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
								"Action":   []any{"iam:CreateRole", "iam:TagRole", "iam:AttachRolePolicy", "iam:PutRolePolicy"},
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
	requireNoDependencyCycle(t, got)

	stmts := got["ProvisionRole"].(map[string]any)["Properties"].(map[string]any)["Policies"].([]any)[0].(map[string]any)["PolicyDocument"].(map[string]any)["Statement"].([]any)
	require.Len(t, stmts, 3)

	rest := stmts[0].(map[string]any)
	require.Equal(t, "Roles", rest["Sid"])
	require.Equal(t, "iam:TagRole", rest["Action"])

	pinned := stmts[1].(map[string]any)
	require.Equal(t, "RolesBounded", pinned["Sid"])
	require.Equal(t, []any{"iam:CreateRole", "iam:AttachRolePolicy", "iam:PutRolePolicy"}, pinned["Action"])
	eq := pinned["Condition"].(map[string]any)["StringEquals"].(map[string]any)
	require.Equal(t, "acme", eq["aws:ResourceTag/team"])
	require.Equal(t, map[string]any{"Ref": workloadBoundaryID}, eq["iam:PermissionsBoundary"])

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
	require.Equal(t, []string{"iam:AttachRolePolicy", "iam:CreateRole", "iam:PutRolePolicy"}, extractStringList(folded["Action"]))
	require.Equal(t, workloadBoundaryARN(), folded["Condition"].(map[string]any)["StringEquals"].(map[string]any)["iam:PermissionsBoundary"])
	require.False(t, referencesLogicalID(boundary, workloadBoundaryID), "the boundary must not reference itself")
}

func TestPinsCreateRoleInSharedPoliciesToBoundaryRef(t *testing.T) {
	const id = "mpinstall0000000000000000a"
	createRole := map[string]any{
		"Effect":   "Allow",
		"Action":   "iam:CreateRole",
		"Resource": "arn:aws:iam::*:role/" + id + "-*",
	}
	resources := map[string]any{
		"PhoneHomeFunction": phoneHomeFixture(id),
		"SharedPolicy": map[string]any{
			"Type": "AWS::IAM::ManagedPolicy",
			"Properties": map[string]any{
				"ManagedPolicyName": id + "-shared",
				"PolicyDocument":    map[string]any{"Version": "2012-10-17", "Statement": []any{createRole}},
			},
		},
		"InlinePolicy": map[string]any{
			"Type": "AWS::IAM::Policy",
			"Properties": map[string]any{
				"PolicyName":     "inline",
				"Roles":          []any{map[string]any{"Ref": "ProvisionRole"}},
				"PolicyDocument": map[string]any{"Version": "2012-10-17", "Statement": []any{createRole}},
			},
		},
		"ProvisionRole": map[string]any{
			"Type": "AWS::IAM::Role",
			"Properties": map[string]any{
				"RoleName":          id + "-provision",
				"ManagedPolicyArns": []any{map[string]any{"Ref": "SharedPolicy"}},
			},
		},
	}

	got := compile(t, resources)
	requireNoUnpinnedPolicyAttach(t, got)
	requireNoDependencyCycle(t, got)

	for _, policyID := range []string{"SharedPolicy", "InlinePolicy"} {
		stmt := got[policyID].(map[string]any)["Properties"].(map[string]any)["PolicyDocument"].(map[string]any)["Statement"].([]any)[0].(map[string]any)
		require.Equal(t, "iam:CreateRole", stmt["Action"], policyID)
		require.Equal(t, map[string]any{"StringEquals": map[string]any{"iam:PermissionsBoundary": map[string]any{"Ref": workloadBoundaryID}}}, stmt["Condition"], policyID)
	}
	require.Equal(t, map[string]any{"Ref": workloadBoundaryID}, got["ProvisionRole"].(map[string]any)["Properties"].(map[string]any)["PermissionsBoundary"])
	require.False(t, referencesLogicalID(got[workloadBoundaryID], workloadBoundaryID), "the boundary must not reference itself")
}

func TestWorstCaseBoundaryRefIsTheFullARN(t *testing.T) {
	require.Equal(t, renderWorstCaseSub(workloadBoundaryARN()["Fn::Sub"]), worstCaseRefString(workloadBoundaryID))
	require.Greater(t, len(worstCaseRefString(workloadBoundaryID)), 64+len("-workload-boundary"))
}

// requireNoDependencyCycle fails when the template's resources depend on each other in a
// loop through Ref, Fn::GetAtt, Fn::Sub variables, or DependsOn, which CloudFormation rejects.
func requireNoDependencyCycle(t *testing.T, resources map[string]any) {
	t.Helper()
	deps := map[string]map[string]bool{}
	for id, raw := range resources {
		deps[id] = map[string]bool{}
		rsrc, _ := raw.(map[string]any)
		for _, dep := range extractAnyList(rsrc["DependsOn"]) {
			if s, ok := dep.(string); ok {
				deps[id][s] = true
			}
		}
		collectResourceDeps(rsrc["Properties"], resources, deps[id])
	}

	const (
		unvisited = iota
		visiting
		done
	)
	state := map[string]int{}
	var visit func(id string, path []string)
	visit = func(id string, path []string) {
		switch state[id] {
		case visiting:
			require.Failf(t, "circular dependency", "%s -> %s", strings.Join(path, " -> "), id)
			return
		case done:
			return
		}
		state[id] = visiting
		for _, dep := range sortedKeys(deps[id]) {
			visit(dep, append(path, id))
		}
		state[id] = done
	}
	for _, id := range sortedKeys(deps) {
		visit(id, nil)
	}
}

func collectResourceDeps(v any, resources map[string]any, out map[string]bool) {
	add := func(name string) {
		name = strings.SplitN(name, ".", 2)[0]
		if _, ok := resources[name]; ok {
			out[name] = true
		}
	}
	switch node := v.(type) {
	case map[string]any:
		if ref, ok := node["Ref"].(string); ok && len(node) == 1 {
			add(ref)
			return
		}
		if getAtt, ok := node["Fn::GetAtt"]; ok && len(node) == 1 {
			switch g := getAtt.(type) {
			case []any:
				if len(g) > 0 {
					if name, ok := g[0].(string); ok {
						add(name)
					}
				}
			case string:
				add(g)
			}
			return
		}
		if sub, ok := node["Fn::Sub"]; ok && len(node) == 1 {
			body := ""
			switch s := sub.(type) {
			case string:
				body = s
			case []any:
				if len(s) > 0 {
					body, _ = s[0].(string)
				}
				if len(s) > 1 {
					collectResourceDeps(s[1], resources, out)
				}
			}
			for _, m := range subVarPattern.FindAllStringSubmatch(body, -1) {
				add(m[1])
			}
			return
		}
		for _, child := range node {
			collectResourceDeps(child, resources, out)
		}
	case []any:
		for _, child := range node {
			collectResourceDeps(child, resources, out)
		}
	}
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
	policyARN, boundary := attachScopingKeys(stmt)
	require.False(t, policyARN)
	require.False(t, boundary)

	stmt["Condition"] = map[string]any{"ArnLike": map[string]any{"iam:PolicyARN": "arn:aws:iam::*:policy/acme-*"}}
	policyARN, boundary = attachScopingKeys(stmt)
	require.True(t, policyARN)
	require.False(t, boundary)
}

func TestSplitsCreateRoleOutOfPolicyARNScopedStatements(t *testing.T) {
	const id = "mpinstall0000000000000000a"
	roleARN := "arn:aws:iam::*:role/" + id + "-*"
	policyARN := map[string]any{"ArnLike": map[string]any{"iam:PolicyARN": "arn:aws:iam::*:policy/acme-*"}}
	resources := map[string]any{
		"PhoneHomeFunction": phoneHomeFixture(id),
		"Role": roleWithStatements(
			map[string]any{
				"Sid":      "Attach",
				"Effect":   "Allow",
				"Action":   []any{"iam:AttachRolePolicy", "iam:CreateRole"},
				"Resource": roleARN,
				"Condition": map[string]any{
					"ArnLike":      policyARN["ArnLike"],
					"StringEquals": map[string]any{"aws:ResourceTag/team": "acme"},
				},
			},
			map[string]any{
				"Effect":    "Allow",
				"Action":    []any{"iam:PutRolePolicy", "iam:CreateRole"},
				"Resource":  roleARN,
				"Condition": policyARN,
			},
			map[string]any{
				"Effect":    "Allow",
				"Action":    []any{"iam:AttachRolePolicy", "iam:AttachGroupPolicy", "iam:DetachRolePolicy"},
				"Resource":  roleARN,
				"Condition": policyARN,
			},
		),
	}
	resources["Role"].(map[string]any)["Properties"].(map[string]any)["RoleName"] = id + "-provision"

	got := compile(t, resources)
	requireNoUnpinnedPolicyAttach(t, got)
	requireNoDependencyCycle(t, got)

	stmts := got["Role"].(map[string]any)["Properties"].(map[string]any)["Policies"].([]any)[0].(map[string]any)["PolicyDocument"].(map[string]any)["Statement"].([]any)
	require.Len(t, stmts, 4)
	boundaryRef := map[string]any{"Ref": workloadBoundaryID}

	attach := stmts[0].(map[string]any)
	require.Equal(t, "Attach", attach["Sid"])
	require.Equal(t, "iam:AttachRolePolicy", attach["Action"])
	require.Equal(t, policyARN["ArnLike"], attach["Condition"].(map[string]any)["ArnLike"])
	require.NotContains(t, attach["Condition"].(map[string]any)["StringEquals"], "iam:PermissionsBoundary")

	createRole := stmts[1].(map[string]any)
	require.Equal(t, "AttachBounded", createRole["Sid"])
	require.Equal(t, "iam:CreateRole", createRole["Action"])
	require.Equal(t, map[string]any{
		"StringEquals": map[string]any{"aws:ResourceTag/team": "acme", "iam:PermissionsBoundary": boundaryRef},
	}, createRole["Condition"])

	puts := stmts[2].(map[string]any)
	require.Equal(t, []any{"iam:PutRolePolicy", "iam:CreateRole"}, puts["Action"])
	require.Equal(t, map[string]any{"StringEquals": map[string]any{"iam:PermissionsBoundary": boundaryRef}}, puts["Condition"])

	untouched := stmts[3].(map[string]any)
	require.Equal(t, []any{"iam:AttachRolePolicy", "iam:AttachGroupPolicy", "iam:DetachRolePolicy"}, untouched["Action"])
	require.Equal(t, policyARN, untouched["Condition"])
}

func TestKeepsStatementsPinnedToABoundary(t *testing.T) {
	stmt := map[string]any{
		"Effect":    "Allow",
		"Action":    []any{"iam:CreateRole", "iam:AttachRolePolicy"},
		"Resource":  "*",
		"Condition": map[string]any{"StringEquals": map[string]any{"iam:PermissionsBoundary": "arn:aws:iam::*:policy/acme-boundary"}},
	}
	keep, attach, err := unscopedAttachActions("Role", stmt)
	require.NoError(t, err)
	require.Empty(t, keep)
	require.Empty(t, attach)
}

func TestRejectsWildcardsCoveringCreateRole(t *testing.T) {
	for name, tc := range map[string]struct {
		action    string
		condition map[string]any
		covered   string
	}{
		"create wildcard":   {action: "iam:Create*", covered: "iam:CreateRole"},
		"role wildcard":     {action: "iam:*Role", covered: "iam:CreateRole"},
		"service wildcard":  {action: "iam:*", covered: "iam:AttachRolePolicy, iam:AttachUserPolicy, iam:CreateRole, iam:PutRolePolicy, iam:PutUserPolicy, iam:AttachGroupPolicy, iam:PutGroupPolicy"},
		"policy arn scoped": {action: "iam:*", condition: map[string]any{"ArnLike": map[string]any{"iam:PolicyARN": "arn:aws:iam::*:policy/acme-*"}}, covered: "iam:CreateRole, iam:PutRolePolicy, iam:PutUserPolicy"},
	} {
		t.Run(name, func(t *testing.T) {
			stmt := map[string]any{"Effect": "Allow", "Action": tc.action, "Resource": "*"}
			if tc.condition != nil {
				stmt["Condition"] = tc.condition
			}
			_, _, err := unscopedAttachActions("Role", stmt)
			require.EqualError(t, err, "Role grants "+tc.action+", which covers "+tc.covered+"; AWS Marketplace templates must list these actions explicitly so they can be pinned to the workload permissions boundary")
		})
	}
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

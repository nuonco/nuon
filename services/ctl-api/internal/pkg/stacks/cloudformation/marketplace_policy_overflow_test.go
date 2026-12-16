package cloudformation

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// overflowingQueueStatements fit the inline limit as written and exceed it, rendered worst
// case, once scoped to the install.
const overflowingQueueStatements = 64

func queueStatements(count int) []any {
	statements := make([]any, 0, count)
	for i := 0; i < count; i++ {
		statements = append(statements, map[string]any{
			"Effect":   "Allow",
			"Action":   []any{"sqs:DeleteQueue", "sqs:SendMessage", "sqs:ReceiveMessage"},
			"Resource": fmt.Sprintf("arn:aws:sqs:*:*:%s-queue-%02d", scopeInstall, i),
		})
	}
	return statements
}

func overflowTemplate(t *testing.T, statements []any, extra map[string]any) []byte {
	t.Helper()
	role := runnerRole()
	role["Condition"] = "ProvisionEnabled"
	delete(role["Properties"].(map[string]any), "Policies")
	resources := map[string]any{
		"PhoneHomeFunction": phoneHomeFixture(scopeInstall),
		"ProvisionRole":     role,
		"ProvisionPolicy": map[string]any{
			"Type":      "AWS::IAM::Policy",
			"Condition": "ProvisionEnabled",
			"Properties": map[string]any{
				"PolicyName":     "provision",
				"Roles":          []any{map[string]any{"Ref": "ProvisionRole"}},
				"PolicyDocument": map[string]any{"Version": "2012-10-17", "Statement": statements},
			},
		},
	}
	for id, rsrc := range extra {
		resources[id] = rsrc
	}
	raw, err := json.Marshal(map[string]any{
		"AWSTemplateFormatVersion": "2010-09-09",
		"Parameters":               map[string]any{"ProvisionEnabled": map[string]any{"Type": "String", "Default": "true"}},
		"Conditions":               map[string]any{"ProvisionEnabled": map[string]any{"Fn::Equals": []any{map[string]any{"Ref": "ProvisionEnabled"}, "true"}}},
		"Resources":                resources,
	})
	require.NoError(t, err)
	return raw
}

func compileOverflow(t *testing.T, raw []byte) (map[string]any, error) {
	t.Helper()
	out, err := ToMarketplaceTemplate(raw, []MarketplaceIdentity{
		{Sentinel: scopeInstall, SecretKey: "install_id"},
		{Sentinel: "mpphonehome00000000000000a", SecretKey: "phone_home_id"},
	}, nil)
	if err != nil {
		return nil, err
	}
	var got map[string]any
	require.NoError(t, json.Unmarshal(out, &got))
	return got["Resources"].(map[string]any), nil
}

func TestMarketplaceTemplateMovesInlineOverflowToManagedPolicies(t *testing.T) {
	statements := queueStatements(overflowingQueueStatements)
	before, err := policyDocumentChars(map[string]any{"Version": "2012-10-17", "Statement": statements})
	require.NoError(t, err)
	require.Less(t, before, maxInlinePolicyChars)

	resources, err := compileOverflow(t, overflowTemplate(t, statements, nil))
	require.NoError(t, err)

	totals, err := inlinePolicyTotals(resources, worstCasePolicyDocumentChars)
	require.NoError(t, err)
	require.LessOrEqual(t, totals["ProvisionRole"], maxInlinePolicyChars)
	t.Logf("inline: %d characters before scoping, %d after moving the overflow", before, totals["ProvisionRole"])

	role := resources["ProvisionRole"].(map[string]any)
	arns := role["Properties"].(map[string]any)["ManagedPolicyArns"].([]any)
	require.NotEmpty(t, arns)
	queues := len(resources["ProvisionPolicy"].(map[string]any)["Properties"].(map[string]any)["PolicyDocument"].(map[string]any)["Statement"].([]any))
	for i, ref := range arns {
		id := ref.(map[string]any)["Ref"].(string)
		require.Equal(t, fmt.Sprintf("ProvisionRoleScopedPolicy%d", i+1), id)
		policy := resources[id].(map[string]any)
		require.Equal(t, "AWS::IAM::ManagedPolicy", policy["Type"])
		require.Equal(t, "ProvisionEnabled", policy["Condition"])
		require.Contains(t, policy["DependsOn"], setupGuardID)
		props := policy["Properties"].(map[string]any)
		name := props["ManagedPolicyName"].(map[string]any)["Fn::Sub"].([]any)[0]
		require.Equal(t, fmt.Sprintf("${MarketplaceInstallId}-provision-scoped-%d", i+1), name)
		n, err := renderedPolicyDocumentLength(policy)
		require.NoError(t, err)
		require.LessOrEqual(t, n, maxManagedPolicyChars)
		queues += len(props["PolicyDocument"].(map[string]any)["Statement"].([]any))
	}
	require.Equal(t, len(statements), queues)

	boundary := resources[workloadBoundaryID].(map[string]any)
	var allowed []any
	for _, raw := range boundary["Properties"].(map[string]any)["PolicyDocument"].(map[string]any)["Statement"].([]any) {
		if raw.(map[string]any)["Effect"] == "Allow" {
			allowed = append(allowed, raw)
		}
	}
	rederived, err := boundaryAllowStatements(resources, controlPlaneRoles(resources))
	require.NoError(t, err)
	rederived, err = foldBoundaryAttachGrants(rederived, workloadBoundaryARN())
	require.NoError(t, err)
	require.Equal(t, canonicalJSONKey(allowed), canonicalJSONKey(rederived))
	require.Contains(t, canonicalJSONKey(allowed), `"sqs:`)
}

func TestMarketplaceTemplateLeavesRolesUnderTheInlineLimitAlone(t *testing.T) {
	resources, err := compileOverflow(t, overflowTemplate(t, queueStatements(10), nil))
	require.NoError(t, err)
	_, attaches := resources["ProvisionRole"].(map[string]any)["Properties"].(map[string]any)["ManagedPolicyArns"]
	require.False(t, attaches)
	for id := range resources {
		require.False(t, strings.Contains(id, "ScopedPolicy"), id)
	}
}

func TestMarketplaceTemplateRejectsOverflowPastTheManagedPolicyQuota(t *testing.T) {
	extra := map[string]any{}
	var refs []any
	for i := 0; i < maxManagedPoliciesPerRole; i++ {
		id := fmt.Sprintf("Named%02d", i)
		extra[id] = map[string]any{
			"Type": "AWS::IAM::ManagedPolicy",
			"Properties": map[string]any{
				"ManagedPolicyName": fmt.Sprintf("%s-named-%02d", scopeInstall, i),
				"PolicyDocument": map[string]any{"Version": "2012-10-17", "Statement": []any{map[string]any{
					"Effect": "Allow", "Action": "sqs:GetQueueUrl", "Resource": fmt.Sprintf("arn:aws:sqs:us-east-1:123456789012:%s-named-%02d", scopeInstall, i),
				}}},
			},
		}
		refs = append(refs, map[string]any{"Ref": id})
	}
	var tpl map[string]any
	require.NoError(t, json.Unmarshal(overflowTemplate(t, queueStatements(overflowingQueueStatements), extra), &tpl))
	tpl["Resources"].(map[string]any)["ProvisionRole"].(map[string]any)["Properties"].(map[string]any)["ManagedPolicyArns"] = refs
	raw, err := json.Marshal(tpl)
	require.NoError(t, err)

	_, err = compileOverflow(t, raw)
	require.ErrorContains(t, err, "role ProvisionRole needs 1 more managed policies to hold its scoped grants, over the IAM limit of 10 per role with the 10 it attaches")
}

func TestCountManagedPolicyARNs(t *testing.T) {
	require.Equal(t, 0, countManagedPolicyARNs(nil))
	require.Equal(t, 3, countManagedPolicyARNs([]any{
		map[string]any{"Ref": "A"},
		"arn:aws:iam::aws:policy/service-role/AWSLambdaBasicExecutionRole",
		map[string]any{"Fn::If": []any{"C", map[string]any{"Ref": "B"}, map[string]any{"Ref": "AWS::NoValue"}}},
	}))
}

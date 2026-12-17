package cloudformation

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/awslabs/goformation/v7/cloudformation"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nuonco/nuon/services/ctl-api/internal"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/stacks"
)

func policyDocumentOfSize(t *testing.T, size int) map[string]any {
	t.Helper()
	prefix := `{"Statement":[{"Action":"s3:GetObject","Effect":"Allow","Resource":"`
	suffix := `"}],"Version":"2012-10-17"}`
	filler := size - len(prefix) - len(suffix)
	require.Positive(t, filler)
	doc := map[string]any{
		"Version": "2012-10-17",
		"Statement": []any{map[string]any{
			"Effect":   "Allow",
			"Action":   "s3:GetObject",
			"Resource": strings.Repeat("a", filler),
		}},
	}
	n, err := policyDocumentChars(doc)
	require.NoError(t, err)
	require.Equal(t, size, n)
	return doc
}

func repeatedStatementDocument(statements int) map[string]any {
	stmts := make([]any, statements)
	for i := range stmts {
		stmts[i] = map[string]any{"Effect": "Allow", "Action": "s3:GetObject", "Resource": "arn:aws:s3:::example-bucket/*"}
	}
	return map[string]any{"Version": "2012-10-17", "Statement": stmts}
}

func sizedInlinePolicy(t *testing.T, name string, size int) map[string]any {
	t.Helper()
	return map[string]any{"PolicyName": name, "PolicyDocument": policyDocumentOfSize(t, size)}
}

func roleResource(policies ...any) map[string]any {
	props := map[string]any{}
	if len(policies) > 0 {
		props["Policies"] = policies
	}
	return map[string]any{"Type": "AWS::IAM::Role", "Properties": props}
}

func attachedPolicyResource(t *testing.T, size int, roles ...any) map[string]any {
	t.Helper()
	return map[string]any{
		"Type": "AWS::IAM::Policy",
		"Properties": map[string]any{
			"PolicyName":     "attached",
			"PolicyDocument": policyDocumentOfSize(t, size),
			"Roles":          roles,
		},
	}
}

func refTo(id string) map[string]any {
	return map[string]any{"Ref": id}
}

func TestValidateInlinePolicySizes(t *testing.T) {
	half := maxInlinePolicyChars / 2

	for _, tc := range []struct {
		name      string
		resources func(t *testing.T) map[string]any
		wantRole  string
		wantSize  int
	}{
		{
			name: "single inline policy at the limit",
			resources: func(t *testing.T) map[string]any {
				return map[string]any{"Role": roleResource(sizedInlinePolicy(t, "a", maxInlinePolicyChars))}
			},
		},
		{
			name: "single inline policy one over the limit",
			resources: func(t *testing.T) map[string]any {
				return map[string]any{"Role": roleResource(sizedInlinePolicy(t, "a", maxInlinePolicyChars+1))}
			},
			wantRole: "Role",
			wantSize: maxInlinePolicyChars + 1,
		},
		{
			name: "several inline policies sum to the limit",
			resources: func(t *testing.T) map[string]any {
				return map[string]any{"Role": roleResource(sizedInlinePolicy(t, "a", half), sizedInlinePolicy(t, "b", half))}
			},
		},
		{
			name: "several inline policies sum over the limit",
			resources: func(t *testing.T) map[string]any {
				return map[string]any{"Role": roleResource(sizedInlinePolicy(t, "a", half), sizedInlinePolicy(t, "b", half), sizedInlinePolicy(t, "c", 200))}
			},
			wantRole: "Role",
			wantSize: half*2 + 200,
		},
		{
			name: "conditional role is counted",
			resources: func(t *testing.T) map[string]any {
				role := roleResource(sizedInlinePolicy(t, "a", maxInlinePolicyChars+10))
				role["Condition"] = "EnableRole"
				return map[string]any{"ConditionalRole": role}
			},
			wantRole: "ConditionalRole",
			wantSize: maxInlinePolicyChars + 10,
		},
		{
			name: "conditional inline policy is counted",
			resources: func(t *testing.T) map[string]any {
				conditional := map[string]any{"Fn::If": []any{"EnableExtra", sizedInlinePolicy(t, "extra", half), refTo("AWS::NoValue")}}
				return map[string]any{"Role": roleResource(sizedInlinePolicy(t, "a", half+1), conditional)}
			},
			wantRole: "Role",
			wantSize: half*2 + 1,
		},
		{
			name: "conditional policy resource is counted",
			resources: func(t *testing.T) map[string]any {
				policy := attachedPolicyResource(t, half, refTo("Role"))
				policy["Condition"] = "EnableExtra"
				return map[string]any{"Role": roleResource(sizedInlinePolicy(t, "a", half+1)), "Extra": policy}
			},
			wantRole: "Role",
			wantSize: half*2 + 1,
		},
		{
			name: "policy attached by Ref is counted",
			resources: func(t *testing.T) map[string]any {
				return map[string]any{
					"Role":   roleResource(sizedInlinePolicy(t, "a", half)),
					"Policy": attachedPolicyResource(t, half+1, refTo("Role")),
				}
			},
			wantRole: "Role",
			wantSize: half*2 + 1,
		},
		{
			name: "policy attached by Ref at the limit",
			resources: func(t *testing.T) map[string]any {
				return map[string]any{
					"Role":   roleResource(sizedInlinePolicy(t, "a", half)),
					"Policy": attachedPolicyResource(t, half, refTo("Role")),
				}
			},
		},
		{
			name: "policy attached to two roles counts toward each",
			resources: func(t *testing.T) map[string]any {
				return map[string]any{
					"RoleA":  roleResource(sizedInlinePolicy(t, "a", half)),
					"RoleB":  roleResource(sizedInlinePolicy(t, "b", 100)),
					"Policy": attachedPolicyResource(t, half+1, refTo("RoleA"), refTo("RoleB")),
				}
			},
			wantRole: "RoleA",
			wantSize: half*2 + 1,
		},
		{
			name: "policy attached to a different role is not counted",
			resources: func(t *testing.T) map[string]any {
				return map[string]any{
					"RoleA":  roleResource(sizedInlinePolicy(t, "a", half)),
					"RoleB":  roleResource(),
					"Policy": attachedPolicyResource(t, maxInlinePolicyChars, refTo("RoleB")),
				}
			},
		},
		{
			name: "policy attached to a role outside the template is ignored",
			resources: func(t *testing.T) map[string]any {
				return map[string]any{"Policy": attachedPolicyResource(t, maxInlinePolicyChars+1, refTo("ExternalRoleName"))}
			},
		},
		{
			name: "whitespace is not counted",
			resources: func(t *testing.T) map[string]any {
				padded := `{"Version":"2012-10-17",` + strings.Repeat(" ", maxInlinePolicyChars) + `"Statement":[]}`
				var doc map[string]any
				require.NoError(t, json.Unmarshal([]byte(padded), &doc))
				return map[string]any{"Role": roleResource(map[string]any{"PolicyName": "a", "PolicyDocument": doc})}
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := validateInlinePolicySizes(tc.resources(t), policyDocumentChars)
			if tc.wantRole == "" {
				require.NoError(t, err)
				return
			}
			require.Error(t, err)
			assert.Contains(t, err.Error(), fmt.Sprintf("role %s has %d characters of inline policies, over the %d character IAM limit", tc.wantRole, tc.wantSize, maxInlinePolicyChars))
		})
	}
}

func TestValidateInlinePolicySizesNamesFirstOverLimitRole(t *testing.T) {
	resources := map[string]any{
		"ZRole": roleResource(sizedInlinePolicy(t, "a", maxInlinePolicyChars+1)),
		"ARole": roleResource(sizedInlinePolicy(t, "a", maxInlinePolicyChars+2)),
	}
	err := validateInlinePolicySizes(resources, policyDocumentChars)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "role ARole has")
}

func TestValidateResourceCount(t *testing.T) {
	resourcesOf := func(n int) map[string]any {
		out := make(map[string]any, n)
		for i := 0; i < n; i++ {
			out[fmt.Sprintf("Topic%d", i)] = map[string]any{"Type": "AWS::SNS::Topic"}
		}
		return out
	}

	for _, tc := range []struct {
		name      string
		resources func() map[string]any
		wantCount int
	}{
		{"empty", func() map[string]any { return nil }, 0},
		{"one under the limit", func() map[string]any { return resourcesOf(maxStackResources - 1) }, 0},
		{"at the limit", func() map[string]any { return resourcesOf(maxStackResources) }, 0},
		{"one over the limit", func() map[string]any { return resourcesOf(maxStackResources + 1) }, maxStackResources + 1},
		{
			"conditional resources are counted",
			func() map[string]any {
				resources := resourcesOf(maxStackResources)
				resources["Conditional"] = map[string]any{"Type": "AWS::SNS::Topic", "Condition": "Disabled"}
				return resources
			},
			maxStackResources + 1,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := validateResourceCount("template", tc.resources())
			if tc.wantCount == 0 {
				require.NoError(t, err)
				return
			}
			require.Error(t, err)
			assert.Contains(t, err.Error(), fmt.Sprintf("template has %d resources, over the %d resource CloudFormation limit", tc.wantCount, maxStackResources))
		})
	}
}

func TestValidateResourceLimitsNamesTheTemplate(t *testing.T) {
	err := validateResourceLimits("marketplace template", map[string]any{"Role": roleResource(sizedInlinePolicy(t, "a", maxInlinePolicyChars+1))}, worstCasePolicyDocumentChars)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "marketplace template: role Role has")
}

func TestToMarketplaceTemplateCountsInjectedResources(t *testing.T) {
	const installSentinel = "mpinstall0000000000000000a"
	identities := []MarketplaceIdentity{{Sentinel: installSentinel, SecretKey: "install_id"}}

	build := func(extra int) []byte {
		resources := map[string]any{"PhoneHomeFunction": phoneHomeFixture(installSentinel)}
		for i := 0; i < extra; i++ {
			resources[fmt.Sprintf("Topic%d", i)] = map[string]any{"Type": "AWS::SNS::Topic"}
		}
		raw, err := json.Marshal(map[string]any{"AWSTemplateFormatVersion": "2010-09-09", "Resources": resources})
		require.NoError(t, err)
		return raw
	}

	out, err := ToMarketplaceTemplate(build(1), identities, nil)
	require.NoError(t, err)
	var compiled struct{ Resources map[string]any }
	require.NoError(t, json.Unmarshal(out, &compiled))
	injected := len(compiled.Resources) - 2
	require.Positive(t, injected)

	_, err = ToMarketplaceTemplate(build(maxStackResources-injected-1), identities, nil)
	require.NoError(t, err)

	_, err = ToMarketplaceTemplate(build(maxStackResources-injected), identities, nil)
	require.Error(t, err)
	assert.Contains(t, err.Error(), fmt.Sprintf("marketplace template has %d resources, over the %d resource CloudFormation limit", maxStackResources+1, maxStackResources))
}

func TestToMarketplaceTemplateRejectsOversizedInlinePolicies(t *testing.T) {
	const installSentinel = "mpinstall0000000000000000a"
	identities := []MarketplaceIdentity{{Sentinel: installSentinel, SecretKey: "install_id"}}

	for _, tc := range []struct {
		name       string
		attachedBy string
		wantErr    bool
	}{
		{"within the limit", "", false},
		{"over the limit with a policy attached by Ref", "ProvisionRole", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			role := roleResource(map[string]any{"PolicyName": "inline", "PolicyDocument": repeatedStatementDocument(60)})
			role["Properties"].(map[string]any)["RoleName"] = installSentinel + "-provision"
			role["Condition"] = "EnableProvision"
			resources := map[string]any{
				"PhoneHomeFunction": phoneHomeFixture(installSentinel),
				"ProvisionRole":     role,
			}
			if tc.attachedBy != "" {
				resources["ProvisionPolicy"] = map[string]any{
					"Type": "AWS::IAM::Policy",
					"Properties": map[string]any{
						"PolicyName":     "attached",
						"PolicyDocument": repeatedStatementDocument(60),
						"Roles":          []any{refTo(tc.attachedBy)},
					},
				}
			}
			raw, err := json.Marshal(map[string]any{
				"AWSTemplateFormatVersion": "2010-09-09",
				"Conditions":               map[string]any{"EnableProvision": map[string]any{"Fn::Equals": []any{"true", "true"}}},
				"Resources":                resources,
			})
			require.NoError(t, err)

			_, err = ToMarketplaceTemplate(raw, identities, nil)
			if !tc.wantErr {
				require.NoError(t, err)
				return
			}
			require.Error(t, err)
			assert.Contains(t, err.Error(), "marketplace template: role ProvisionRole has")
			assert.Contains(t, err.Error(), fmt.Sprintf("over the %d character IAM limit", maxInlinePolicyChars))
		})
	}
}

func TestValidateMarketplaceNestedTemplateResourceCount(t *testing.T) {
	nestedOf := func(n int) []byte {
		var b strings.Builder
		b.WriteString("Resources:\n")
		for i := 0; i < n; i++ {
			fmt.Fprintf(&b, "  Topic%d:\n    Type: AWS::SNS::Topic\n", i)
		}
		return []byte(b.String())
	}

	require.NoError(t, ValidateMarketplaceCustomNestedTemplate("custom", nestedOf(maxStackResources), nil))
	err := ValidateMarketplaceCustomNestedTemplate("custom", nestedOf(maxStackResources+1), nil)
	require.Error(t, err)
	assert.Contains(t, err.Error(), fmt.Sprintf(`nested template "custom" has %d resources, over the %d resource CloudFormation limit`, maxStackResources+1, maxStackResources))

	err = ValidateMarketplaceNuonNestedTemplate(NestedTemplateVPC, "vpc", nestedOf(maxStackResources+1), nil)
	require.Error(t, err)
	assert.Contains(t, err.Error(), `nested template "vpc" has`)
}

func TestValidateMarketplaceNuonNestedTemplateInlinePolicySize(t *testing.T) {
	policy, err := json.Marshal(policyDocumentOfSize(t, maxInlinePolicyChars+1))
	require.NoError(t, err)
	template := fmt.Sprintf(`
Resources:
  InstanceRole:
    Type: AWS::IAM::Role
    Properties:
      RoleName: !Sub "${InstallID}-runner-instance"
      Policies:
        - PolicyName: big
          PolicyDocument: %s
`, policy)

	err = ValidateMarketplaceNuonNestedTemplate(NestedTemplateRunner, "runner", []byte(template), []string{"InstallID"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), fmt.Sprintf(`nested template "runner": role InstanceRole has %d characters of inline policies`, maxInlinePolicyChars+1))
}

// validateTemplateLimits fails the render when the template is over a CloudFormation or
// IAM limit that CloudFormation only reports once the buyer launches the stack, after
// which the whole stack rolls back.
func validateTemplateLimits(tmpl *cloudformation.Template) error {
	raw, err := tmpl.JSON()
	if err != nil {
		return fmt.Errorf("marshal template: %w", err)
	}
	var doc struct {
		Resources map[string]any
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return fmt.Errorf("decode template: %w", err)
	}
	return validateResourceLimits("template", doc.Resources, policyDocumentChars)
}

func TestDefaultInstallStackIsWithinLimits(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(mockVPCTemplateYAML))
	}))
	defer server.Close()

	for _, local := range []bool{false, true} {
		t.Run(fmt.Sprintf("local runners %t", local), func(t *testing.T) {
			inp := &stacks.TemplateInput{
				Install:                    &app.Install{ID: "inl123", AppID: "app123", OrgID: "org123"},
				Runner:                     &app.Runner{ID: "run123"},
				Settings:                   &app.RunnerGroupSettings{},
				CloudFormationStackVersion: &app.InstallStackVersion{PhoneHomeURL: server.URL + "/phone-home"},
				PhonehomeScript:            "print('phone home')",
				AppCfg: &app.AppConfig{StackConfig: app.AppStackConfig{
					VPCNestedTemplateURL:    server.URL + "/vpc.yaml",
					RunnerNestedTemplateURL: server.URL + "/runner.yaml",
				}},
			}
			tpl := &Templates{cfg: &internal.Config{UseLocalRunners: local}}
			tmpl, err := tpl.getAWSTemplate(inp)
			require.NoError(t, err)
			require.NoError(t, validateTemplateLimits(tmpl))
		})
	}
}

func TestRepresentativeMarketplaceTemplateIsWithinLimits(t *testing.T) {
	const installSentinel = "mpinstall0000000000000000a"
	statementPolicy := func(name string, statements int) map[string]any {
		return map[string]any{"PolicyName": name, "PolicyDocument": repeatedStatementDocument(statements)}
	}
	provision := roleResource(statementPolicy("a", 30), statementPolicy("b", 30))
	provision["Properties"].(map[string]any)["RoleName"] = installSentinel + "-provision"
	maintenance := roleResource()
	maintenance["Properties"].(map[string]any)["RoleName"] = installSentinel + "-maintenance"
	maintenance["Condition"] = "EnableMaintenance"

	resources := compile(t, map[string]any{
		"PhoneHomeFunction": phoneHomeFixture(installSentinel),
		"ProvisionRole":     provision,
		"MaintenanceRole":   maintenance,
		"MaintenancePolicy": map[string]any{
			"Type": "AWS::IAM::Policy",
			"Properties": map[string]any{
				"PolicyName":     "attached",
				"PolicyDocument": repeatedStatementDocument(60),
				"Roles":          []any{refTo("MaintenanceRole")},
			},
		},
	})
	require.NoError(t, validateInlinePolicySizes(resources, worstCasePolicyDocumentChars))
	require.NoError(t, validateResourceCount("marketplace template", resources))
}

func stackNameStatementDocument(statements int) map[string]any {
	stmts := make([]any, statements)
	for i := range stmts {
		stmts[i] = map[string]any{
			"Effect":   "Allow",
			"Action":   "s3:GetObject",
			"Resource": map[string]any{"Fn::Sub": "arn:aws:s3:::${AWS::StackName}/*"},
		}
	}
	return map[string]any{"Version": "2012-10-17", "Statement": stmts}
}

func TestWorstCaseInlinePolicySizeCountsResolvedReferences(t *testing.T) {
	doc := stackNameStatementDocument(1)
	written, err := policyDocumentChars(doc)
	require.NoError(t, err)
	worst, err := worstCasePolicyDocumentChars(doc)
	require.NoError(t, err)
	require.Equal(t, written-len(`{"Fn::Sub":}`)-len("${AWS::StackName}")+64, worst)

	role := roleResource(map[string]any{"PolicyName": "a", "PolicyDocument": stackNameStatementDocument(100)})
	resources := map[string]any{"Role": role}
	writtenTotals, err := inlinePolicyTotals(resources, policyDocumentChars)
	require.NoError(t, err)
	require.LessOrEqual(t, writtenTotals["Role"], maxInlinePolicyChars)
	require.NoError(t, validateResourceLimits("template", resources, policyDocumentChars))

	err = validateResourceLimits("marketplace template", resources, worstCasePolicyDocumentChars)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "marketplace template: role Role has")
}

func TestToMarketplaceTemplateMeasuresInlinePoliciesWorstCase(t *testing.T) {
	const installSentinel = "mpinstall0000000000000000a"
	role := roleResource(map[string]any{"PolicyName": "inline", "PolicyDocument": stackNameStatementDocument(100)})
	role["Properties"].(map[string]any)["RoleName"] = installSentinel + "-provision"
	raw, err := json.Marshal(map[string]any{
		"AWSTemplateFormatVersion": "2010-09-09",
		"Resources": map[string]any{
			"PhoneHomeFunction": phoneHomeFixture(installSentinel),
			"ProvisionRole":     role,
		},
	})
	require.NoError(t, err)

	_, err = ToMarketplaceTemplate(raw, []MarketplaceIdentity{{Sentinel: installSentinel, SecretKey: "install_id"}}, nil)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "marketplace template: role ProvisionRole has")
}

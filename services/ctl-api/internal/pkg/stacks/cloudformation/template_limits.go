package cloudformation

import (
	"bytes"
	"encoding/json"
	"fmt"

	"github.com/awslabs/goformation/v7/cloudformation"
)

const (
	maxInlinePolicyChars = 10240
	maxStackResources    = 500
)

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

// policySizer measures a policy document the way IAM counts it against a size limit.
type policySizer func(doc any) (int, error)

func validateResourceLimits(label string, resources map[string]any, size policySizer) error {
	if err := validateResourceCount(label, resources); err != nil {
		return err
	}
	if err := validateInlinePolicySizes(resources, size); err != nil {
		return fmt.Errorf("%s: %w", label, err)
	}
	return nil
}

// validateResourceCount counts every resource, whether or not its Condition is enabled,
// because CloudFormation's limit applies to the template as written.
func validateResourceCount(label string, resources map[string]any) error {
	if len(resources) > maxStackResources {
		return fmt.Errorf("%s has %d resources, over the %d resource CloudFormation limit", label, len(resources), maxStackResources)
	}
	return nil
}

// validateInlinePolicySizes sums, for each role, the inline policies in its Policies
// property and the AWS::IAM::Policy resources that name it in Roles. Every role and policy
// counts whether or not its Condition is enabled, so a buyer who turns every role on
// cannot exceed the IAM limit.
func validateInlinePolicySizes(resources map[string]any, size policySizer) error {
	totals, err := inlinePolicyTotals(resources, size)
	if err != nil {
		return err
	}
	for _, id := range sortedKeys(totals) {
		if totals[id] > maxInlinePolicyChars {
			return fmt.Errorf("role %s has %d characters of inline policies, over the %d character IAM limit", id, totals[id], maxInlinePolicyChars)
		}
	}
	return nil
}

func inlinePolicyTotals(resources map[string]any, size policySizer) (map[string]int, error) {
	totals := map[string]int{}
	ids := sortedKeys(resources)
	roles := map[string]bool{}
	for _, id := range ids {
		if resourceType(resources[id]) == "AWS::IAM::Role" {
			roles[id] = true
		}
	}

	for _, id := range ids {
		props := resourceProperties(resources[id])
		switch resourceType(resources[id]) {
		case "AWS::IAM::Role":
			for _, doc := range inlinePolicyDocuments(props["Policies"]) {
				n, err := size(doc)
				if err != nil {
					return nil, fmt.Errorf("role %s inline policy: %w", id, err)
				}
				totals[id] += n
			}
		case "AWS::IAM::Policy":
			doc, ok := props["PolicyDocument"]
			if !ok {
				continue
			}
			n, err := size(doc)
			if err != nil {
				return nil, fmt.Errorf("inline policy %s: %w", id, err)
			}
			attached := map[string]bool{}
			collectRoleRefs(props["Roles"], roles, attached)
			for roleID := range attached {
				totals[roleID] += n
			}
		}
	}
	return totals, nil
}

func resourceType(v any) string {
	rsrc, _ := v.(map[string]any)
	typ, _ := rsrc["Type"].(string)
	return typ
}

func resourceProperties(v any) map[string]any {
	rsrc, _ := v.(map[string]any)
	props, _ := rsrc["Properties"].(map[string]any)
	return props
}

func policyDocumentChars(doc any) (int, error) {
	encoded, err := json.Marshal(doc)
	if err != nil {
		return 0, err
	}
	var compact bytes.Buffer
	if err := json.Compact(&compact, encoded); err != nil {
		return 0, err
	}
	return compact.Len(), nil
}

// worstCasePolicyDocumentChars measures a policy document with every reference rendered at
// its longest, the same render managed policies are checked with, since a reference such
// as ${AWS::StackName} can resolve to more characters than its text.
func worstCasePolicyDocumentChars(doc any) (int, error) {
	return policyDocumentChars(worstCaseRenderedValue(doc))
}

// inlinePolicyDocuments returns the PolicyDocument of every entry in a role's Policies,
// taking both branches of an Fn::If.
func inlinePolicyDocuments(v any) []any {
	switch node := v.(type) {
	case []any:
		var docs []any
		for _, elem := range node {
			docs = append(docs, inlinePolicyDocuments(elem)...)
		}
		return docs
	case map[string]any:
		if doc, ok := node["PolicyDocument"]; ok {
			return []any{doc}
		}
		if branches, ok := node["Fn::If"].([]any); ok && len(branches) == 3 {
			return append(inlinePolicyDocuments(branches[1]), inlinePolicyDocuments(branches[2])...)
		}
	}
	return nil
}

func collectRoleRefs(v any, roles, found map[string]bool) {
	switch node := v.(type) {
	case []any:
		for _, elem := range node {
			collectRoleRefs(elem, roles, found)
		}
	case map[string]any:
		if ref, ok := node["Ref"].(string); ok {
			if roles[ref] {
				found[ref] = true
			}
			return
		}
		for _, child := range node {
			collectRoleRefs(child, roles, found)
		}
	}
}

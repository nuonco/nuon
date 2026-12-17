package cloudformation

import (
	"fmt"
)

// maxManagedPoliciesPerRole is IAM's default quota of managed policies attached to a role.
const maxManagedPoliciesPerRole = 10

// moveInlinePolicyOverflow keeps every runner role under IAM's inline policy limit once
// its grants are scoped to the install. The last statements of the role's own policies
// move into managed policies named after the role, so they start with the install ID like
// every other policy the Quick Launch role may create. It runs after the policy attach
// grants are pinned, when statements have their final size. Moving a statement does not
// change what the role is allowed, so the workload boundary derived from these statements
// still covers it.
func moveInlinePolicyOverflow(resources map[string]any) error {
	totals, err := inlinePolicyTotals(resources, worstCasePolicyDocumentChars)
	if err != nil {
		return err
	}
	roles := runnerRoles(resources, "")
	for _, roleID := range sortedKeys(totals) {
		if roles[roleID] && totals[roleID] > maxInlinePolicyChars {
			if err := moveRoleInlineOverflow(resources, roleID, totals[roleID]); err != nil {
				return err
			}
		}
	}
	return nil
}

func moveRoleInlineOverflow(resources map[string]any, roleID string, total int) error {
	role, _ := resources[roleID].(map[string]any)
	props, _ := role["Properties"].(map[string]any)

	var moved []any
	docs := ownInlinePolicyDocuments(resources, roleID)
	for i := len(docs) - 1; i >= 0 && total > maxInlinePolicyChars; i-- {
		stmts, _ := docs[i]["Statement"].([]any)
		for len(stmts) > 1 && total > maxInlinePolicyChars {
			last := stmts[len(stmts)-1]
			n, err := worstCasePolicyDocumentChars(last)
			if err != nil {
				return err
			}
			stmts = stmts[:len(stmts)-1]
			total -= n + len(",")
			moved = append([]any{last}, moved...)
		}
		docs[i]["Statement"] = stmts
	}
	if total > maxInlinePolicyChars {
		return fmt.Errorf("role %s has %d characters of inline policies after moving %d statements to managed policies, over the %d character IAM limit", roleID, total, len(moved), maxInlinePolicyChars)
	}

	batches, err := packManagedPolicies(roleID, moved)
	if err != nil {
		return err
	}
	attached := countManagedPolicyARNs(props["ManagedPolicyArns"])
	if attached+len(batches) > maxManagedPoliciesPerRole {
		return fmt.Errorf("role %s needs %d more managed policies to hold its scoped grants, over the IAM limit of %d per role with the %d it attaches", roleID, len(batches), maxManagedPoliciesPerRole, attached)
	}

	arns, ok := props["ManagedPolicyArns"].([]any)
	if !ok && props["ManagedPolicyArns"] != nil {
		return fmt.Errorf("role %s lists ManagedPolicyArns in a form its scoped grants cannot be added to", roleID)
	}
	for i, batch := range batches {
		suffix := fmt.Sprintf("-scoped-%d", i+1)
		name, ok := suffixedName(props["RoleName"], suffix)
		if !ok {
			return fmt.Errorf("role %s has no literal or Fn::Sub RoleName to name its scoped managed policies after", roleID)
		}
		id := uniqueLogicalID(resources, fmt.Sprintf("%sScopedPolicy%d", roleID, i+1))
		policy := map[string]any{
			"Type": "AWS::IAM::ManagedPolicy",
			"Properties": map[string]any{
				"ManagedPolicyName": name,
				"PolicyDocument":    map[string]any{"Version": "2012-10-17", "Statement": batch},
			},
		}
		if cond, ok := role["Condition"]; ok {
			policy["Condition"] = cond
		}
		resources[id] = policy
		arns = append(arns, map[string]any{"Ref": id})
	}
	props["ManagedPolicyArns"] = arns
	return nil
}

// ownInlinePolicyDocuments returns the role's inline policies and the AWS::IAM::Policy
// resources attached to it alone under the same condition, so moving their statements to
// a managed policy attached to the role changes nothing for any other role.
func ownInlinePolicyDocuments(resources map[string]any, roleID string) []map[string]any {
	role, _ := resources[roleID].(map[string]any)
	props, _ := role["Properties"].(map[string]any)
	var docs []map[string]any
	inline, _ := props["Policies"].([]any)
	for _, p := range inline {
		policy, _ := p.(map[string]any)
		if doc, ok := policy["PolicyDocument"].(map[string]any); ok {
			docs = append(docs, doc)
		}
	}
	for _, id := range sortedKeys(resources) {
		rsrc, _ := resources[id].(map[string]any)
		if rsrc["Type"] != "AWS::IAM::Policy" || canonicalJSONKey(rsrc["Condition"]) != canonicalJSONKey(role["Condition"]) {
			continue
		}
		policyProps, _ := rsrc["Properties"].(map[string]any)
		targets, _ := policyProps["Roles"].([]any)
		if len(targets) != 1 || canonicalJSONKey(targets[0]) != canonicalJSONKey(map[string]any{"Ref": roleID}) {
			continue
		}
		if doc, ok := policyProps["PolicyDocument"].(map[string]any); ok {
			docs = append(docs, doc)
		}
	}
	return docs
}

func packManagedPolicies(roleID string, statements []any) ([][]any, error) {
	var batches [][]any
	var current []any
	for _, stmt := range statements {
		candidate := append(append([]any{}, current...), stmt)
		n, err := renderedPolicyDocumentLength(map[string]any{"Properties": map[string]any{
			"PolicyDocument": map[string]any{"Version": "2012-10-17", "Statement": candidate},
		}})
		if err != nil {
			return nil, err
		}
		if n <= maxManagedPolicyChars {
			current = candidate
			continue
		}
		if len(current) == 0 {
			return nil, fmt.Errorf("role %s has a statement that is %d characters once scoped to the install, over the %d character managed policy limit", roleID, n, maxManagedPolicyChars)
		}
		batches = append(batches, current)
		current = []any{stmt}
	}
	if len(current) > 0 {
		batches = append(batches, current)
	}
	return batches, nil
}

// countManagedPolicyARNs counts what a role attaches when every condition picks the branch
// with more policies.
func countManagedPolicyARNs(v any) int {
	switch node := v.(type) {
	case nil:
		return 0
	case []any:
		total := 0
		for _, item := range node {
			total += countManagedPolicyARNs(item)
		}
		return total
	case map[string]any:
		if isNoValueRef(node) {
			return 0
		}
		if branches, ok := node["Fn::If"].([]any); ok && len(branches) == 3 {
			return max(countManagedPolicyARNs(branches[1]), countManagedPolicyARNs(branches[2]))
		}
	}
	return 1
}

func suffixedName(name any, suffix string) (any, bool) {
	switch node := name.(type) {
	case string:
		return node + suffix, true
	case map[string]any:
		switch sub := node["Fn::Sub"].(type) {
		case string:
			return map[string]any{"Fn::Sub": sub + suffix}, true
		case []any:
			if pattern, ok := sub[0].(string); ok && len(sub) == 2 {
				return map[string]any{"Fn::Sub": []any{pattern + suffix, sub[1]}}, true
			}
		}
	}
	return nil, false
}

func uniqueLogicalID(resources map[string]any, base string) string {
	id := base
	for n := 2; resources[id] != nil; n++ {
		id = fmt.Sprintf("%s%d", base, n)
	}
	return id
}

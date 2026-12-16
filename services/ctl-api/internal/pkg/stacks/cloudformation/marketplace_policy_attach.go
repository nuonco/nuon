package cloudformation

import (
	"fmt"
	"path"
	"sort"
	"strings"
)

// AWS Marketplace rejects a template whose policies let a role attach or put an arbitrary
// policy on another principal, because that is a path to admin. Each such grant must be
// pinned with iam:PolicyARN or iam:PermissionsBoundary. Pinning it to the workload boundary
// keeps it usable for every role Terraform creates (the boundary refuses roles without
// itself) and for nothing else.
var boundedAttachActions = []string{
	"iam:AttachRolePolicy",
	"iam:AttachUserPolicy",
	"iam:PutRolePolicy",
	"iam:PutUserPolicy",
}

// Group policy actions have no iam:PermissionsBoundary condition key, so they can only be
// pinned with iam:PolicyARN in the source policy.
var unboundableAttachActions = []string{"iam:AttachGroupPolicy", "iam:PutGroupPolicy"}

func workloadBoundaryARN() map[string]any {
	return map[string]any{
		"Fn::Sub": "arn:${AWS::Partition}:iam::${AWS::AccountId}:policy/${AWS::StackName}-workload-boundary",
	}
}

func hasAttachScopingCondition(stmt map[string]any) bool {
	cond, _ := stmt["Condition"].(map[string]any)
	for op, raw := range cond {
		base := strings.ToLower(op)
		base = strings.TrimPrefix(strings.TrimPrefix(base, "foranyvalue:"), "forallvalues:")
		switch base {
		case "stringequals", "stringequalsignorecase", "stringlike", "arnequals", "arnlike":
		default:
			continue
		}
		keys, _ := raw.(map[string]any)
		for k := range keys {
			switch strings.ToLower(k) {
			case "iam:policyarn", "iam:permissionsboundary":
				return true
			}
		}
	}
	return false
}

func actionPatternMatches(pattern, action string) bool {
	ok, err := path.Match(strings.ToLower(pattern), strings.ToLower(action))
	return err == nil && ok
}

// unscopedAttachActions splits an Allow statement's actions into the policy attach actions
// that need a boundary condition and everything else. A wildcard that covers an attach
// action is rejected: it cannot be narrowed without rewriting the rest of what it grants.
func unscopedAttachActions(logicalID string, stmt map[string]any) ([]string, []string, error) {
	if stmt["Effect"] != "Allow" || hasAttachScopingCondition(stmt) {
		return nil, nil, nil
	}
	var keep, attach []string
	for _, a := range extractStringList(stmt["Action"]) {
		for _, u := range unboundableAttachActions {
			if strings.EqualFold(a, u) {
				return nil, nil, fmt.Errorf("%s grants %s without an iam:PolicyARN condition, which AWS Marketplace rejects", logicalID, u)
			}
		}
		exact := ""
		for _, candidate := range boundedAttachActions {
			if strings.EqualFold(a, candidate) {
				exact = candidate
				break
			}
		}
		if exact != "" {
			attach = append(attach, exact)
			continue
		}
		if strings.ContainsAny(a, "*?") {
			for _, candidate := range append(append([]string{}, unboundableAttachActions...), boundedAttachActions...) {
				if actionPatternMatches(a, candidate) {
					return nil, nil, fmt.Errorf("%s grants %s, which covers %s; list the IAM actions explicitly so the policy attach grant can be pinned to the workload boundary", logicalID, a, candidate)
				}
			}
		}
		keep = append(keep, a)
	}
	return keep, attach, nil
}

func actionValue(actions []string) any {
	if len(actions) == 1 {
		return actions[0]
	}
	out := make([]any, len(actions))
	for i, a := range actions {
		out[i] = a
	}
	return out
}

func withPermissionsBoundary(cond any, boundaryARN any) map[string]any {
	out := map[string]any{}
	if existing, ok := cond.(map[string]any); ok {
		for op, raw := range existing {
			if keys, ok := raw.(map[string]any); ok {
				copied := make(map[string]any, len(keys))
				for k, v := range keys {
					copied[k] = v
				}
				out[op] = copied
				continue
			}
			out[op] = raw
		}
	}
	eq, _ := out["StringEquals"].(map[string]any)
	if eq == nil {
		eq = map[string]any{}
		out["StringEquals"] = eq
	}
	eq["iam:PermissionsBoundary"] = boundaryARN
	return out
}

func boundPolicyAttachInDocument(logicalID string, doc map[string]any, boundaryARN any) (bool, error) {
	var stmts []any
	switch s := doc["Statement"].(type) {
	case []any:
		stmts = s
	case map[string]any:
		stmts = []any{s}
	default:
		return false, nil
	}

	changed := false
	out := make([]any, 0, len(stmts))
	for _, raw := range stmts {
		stmt, ok := raw.(map[string]any)
		if !ok {
			out = append(out, raw)
			continue
		}
		keep, attach, err := unscopedAttachActions(logicalID, stmt)
		if err != nil {
			return false, err
		}
		if len(attach) == 0 {
			out = append(out, raw)
			continue
		}
		changed = true
		bound := make(map[string]any, len(stmt)+1)
		for k, v := range stmt {
			bound[k] = v
		}
		bound["Action"] = actionValue(attach)
		bound["Condition"] = withPermissionsBoundary(stmt["Condition"], boundaryARN)
		if len(keep) > 0 {
			rest := make(map[string]any, len(stmt))
			for k, v := range stmt {
				rest[k] = v
			}
			rest["Action"] = actionValue(keep)
			out = append(out, rest)
			if sid, ok := stmt["Sid"].(string); ok && sid != "" {
				bound["Sid"] = sid + "Bounded"
			}
		}
		out = append(out, bound)
	}
	doc["Statement"] = out
	return changed, nil
}

// boundPolicyAttachGrants pins every unconditioned policy attach grant outside the
// workload boundary to that boundary. The boundary itself is handled when it is built,
// where the grants are folded into one statement to stay under the managed policy limit.
func boundPolicyAttachGrants(resources map[string]any) error {
	boundaryARN := workloadBoundaryARN()
	for _, id := range sortedKeys(resources) {
		if id == workloadBoundaryID {
			continue
		}
		rsrc, ok := resources[id].(map[string]any)
		if !ok {
			continue
		}
		props, _ := rsrc["Properties"].(map[string]any)
		switch rsrc["Type"] {
		case "AWS::IAM::Role":
			policies, _ := props["Policies"].([]any)
			for _, p := range policies {
				policy, _ := p.(map[string]any)
				doc, _ := policy["PolicyDocument"].(map[string]any)
				if doc == nil {
					continue
				}
				if _, err := boundPolicyAttachInDocument(id, doc, boundaryARN); err != nil {
					return err
				}
			}
		case "AWS::IAM::Policy", "AWS::IAM::ManagedPolicy":
			doc, _ := props["PolicyDocument"].(map[string]any)
			if doc == nil {
				continue
			}
			before, err := renderedPolicyDocumentLength(rsrc)
			if err != nil {
				return err
			}
			changed, err := boundPolicyAttachInDocument(id, doc, boundaryARN)
			if err != nil {
				return err
			}
			if !changed || rsrc["Type"] != "AWS::IAM::ManagedPolicy" {
				continue
			}
			n, err := renderedPolicyDocumentLength(rsrc)
			if err != nil {
				return err
			}
			if before <= maxManagedPolicyChars && n > maxManagedPolicyChars {
				return fmt.Errorf("managed policy %s is %d characters once its policy attach grants are pinned to the workload boundary, over the %d character IAM limit", id, n, maxManagedPolicyChars)
			}
		}
	}
	return nil
}

// foldBoundaryAttachGrants removes unconditioned policy attach actions from the boundary's
// allow statements and grants them once, only on principals that carry this boundary.
func foldBoundaryAttachGrants(statements []any, boundaryARN any) ([]any, error) {
	attach := map[string]bool{}
	out := make([]any, 0, len(statements)+1)
	for _, raw := range statements {
		stmt, ok := raw.(map[string]any)
		if !ok {
			out = append(out, raw)
			continue
		}
		keep, found, err := unscopedAttachActions(workloadBoundaryID, stmt)
		if err != nil {
			return nil, err
		}
		if len(found) == 0 {
			out = append(out, raw)
			continue
		}
		for _, a := range found {
			attach[a] = true
		}
		if len(keep) == 0 {
			continue
		}
		rest := make(map[string]any, len(stmt))
		for k, v := range stmt {
			rest[k] = v
		}
		rest["Action"] = actionValue(keep)
		out = append(out, rest)
	}
	if len(attach) == 0 {
		return out, nil
	}

	actions := make([]string, 0, len(attach))
	for a := range attach {
		actions = append(actions, a)
	}
	sort.Strings(actions)
	// These actions only act on principals in the caller's own account, so "*" grants
	// exactly what role/* and user/* would, in fewer characters.
	return append(out, buildAllowStatement(actions, []any{"*"}, map[string]any{
		"StringEquals": map[string]any{"iam:PermissionsBoundary": boundaryARN},
	})), nil
}

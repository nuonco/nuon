package cloudformation

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
)

var (
	subVarPattern        = regexp.MustCompile(`\$\{([^!}][^}]*)\}`)
	secretResolvePattern = regexp.MustCompile(`\{\{resolve:secretsmanager:[^}]+\}\}`)
)

// stripSupersededRoleBoundaries removes the vendor's permissions boundaries from the
// template's roles, since every role gets the workload boundary instead. Removing a
// boundary lifts a role to whatever its own policies grant, so only a boundary that
// allows everything (Action "*" on Resource "*", no condition, no Deny) can go: a narrower
// one, or one this compiler cannot read, is rejected rather than silently widened.
func stripSupersededRoleBoundaries(doc, resources map[string]any) error {
	superseded := map[string]bool{}
	for _, id := range sortedKeys(resources) {
		rsrc, ok := resources[id].(map[string]any)
		if !ok || rsrc["Type"] != "AWS::IAM::Role" {
			continue
		}
		props, _ := rsrc["Properties"].(map[string]any)
		if props == nil {
			continue
		}
		pb, ok := props["PermissionsBoundary"]
		if !ok {
			continue
		}
		refs := 0
		for _, ref := range collectRefs(pb) {
			if ref == "AWS::NoValue" {
				continue
			}
			refs++
			if ref != workloadBoundaryID {
				superseded[ref] = true
			}
		}
		if refs == 0 && !isNoValueRef(pb) {
			return fmt.Errorf("role %s has a permissions boundary that is not a managed policy in this template, so a Marketplace template cannot check it: drop the boundary or define it as a managed policy that allows every action on every resource", id)
		}
		delete(props, "PermissionsBoundary")
	}

	for _, policyID := range sortedKeys(superseded) {
		rsrc, ok := resources[policyID].(map[string]any)
		if !ok || rsrc["Type"] != "AWS::IAM::ManagedPolicy" {
			return fmt.Errorf("permissions boundary %s is not a managed policy in this template, so a Marketplace template cannot check it: drop the boundary or define it as a managed policy that allows every action on every resource", policyID)
		}
		props, _ := rsrc["Properties"].(map[string]any)
		if hasDenyStatement(props["PolicyDocument"]) {
			return fmt.Errorf("permissions boundary %s has Deny statements, which a Marketplace template cannot keep: every role gets the workload boundary instead, so move the denies into the role's own policies", policyID)
		}
		if !allowsEverything(props["PolicyDocument"]) {
			return fmt.Errorf("permissions boundary %s is narrower than every action on every resource, which a Marketplace template cannot keep: every role gets the workload boundary instead, so removing it would grant the role more than the boundary allows. Drop the boundary and put the limits in the role's own policies", policyID)
		}
		referenced := referencesLogicalID(doc["Outputs"], policyID)
		if !referenced {
			for _, otherID := range sortedKeys(resources) {
				if otherID == policyID {
					continue
				}
				if referencesLogicalID(resources[otherID], policyID) {
					referenced = true
					break
				}
			}
		}
		if !referenced {
			delete(resources, policyID)
		}
	}
	return nil
}

func isNoValueRef(v any) bool {
	node, _ := v.(map[string]any)
	ref, _ := node["Ref"].(string)
	return len(node) == 1 && ref == "AWS::NoValue"
}

func allowsEverything(document any) bool {
	for _, stmt := range allowStatements(document) {
		st, _ := stmt.(map[string]any)
		if st["Condition"] != nil || st["NotAction"] != nil || st["NotResource"] != nil {
			continue
		}
		if listHasStar(st["Action"]) && listHasStar(st["Resource"]) {
			return true
		}
	}
	return false
}

func listHasStar(v any) bool {
	for _, item := range extractAnyList(v) {
		if s, ok := item.(string); ok && s == "*" {
			return true
		}
	}
	return false
}

func collectRefs(v any) []string {
	var out []string
	switch node := v.(type) {
	case map[string]any:
		if ref, ok := node["Ref"].(string); ok {
			return []string{ref}
		}
		for _, k := range sortedKeys(node) {
			out = append(out, collectRefs(node[k])...)
		}
	case []any:
		for _, child := range node {
			out = append(out, collectRefs(child)...)
		}
	}
	return out
}

func hasDenyStatement(document any) bool {
	doc, _ := document.(map[string]any)
	var raw []any
	switch st := doc["Statement"].(type) {
	case []any:
		raw = st
	case map[string]any:
		raw = []any{st}
	}
	for _, item := range raw {
		if stmt, ok := item.(map[string]any); ok && stmt["Effect"] == "Deny" {
			return true
		}
	}
	return false
}

func referencesLogicalID(v any, target string) bool {
	switch node := v.(type) {
	case string:
		return node == target || strings.Contains(node, "${"+target+"}") || strings.Contains(node, "${"+target+".")
	case []any:
		for _, child := range node {
			if referencesLogicalID(child, target) {
				return true
			}
		}
	case map[string]any:
		if ref, ok := node["Ref"].(string); ok && ref == target {
			return true
		}
		switch ga := node["Fn::GetAtt"].(type) {
		case string:
			if ga == target || strings.HasPrefix(ga, target+".") {
				return true
			}
		case []any:
			if len(ga) > 0 && fmt.Sprint(ga[0]) == target {
				return true
			}
		}
		for _, child := range node {
			if referencesLogicalID(child, target) {
				return true
			}
		}
	}
	return false
}

func renderedPolicyDocumentLength(policy map[string]any) (int, error) {
	props, _ := policy["Properties"].(map[string]any)
	rendered := worstCaseRenderedValue(props["PolicyDocument"])
	doc, err := json.Marshal(rendered)
	if err != nil {
		return 0, err
	}
	return len(doc), nil
}

func worstCaseRenderedValue(v any) any {
	switch node := v.(type) {
	case string:
		return expandSecretResolves(node)
	case []any:
		out := make([]any, len(node))
		for i, elem := range node {
			out[i] = worstCaseRenderedValue(elem)
		}
		return out
	case map[string]any:
		if len(node) == 1 {
			if ref, ok := node["Ref"].(string); ok {
				return worstCaseRefString(ref)
			}
			if sub, exists := node["Fn::Sub"]; exists {
				return renderWorstCaseSub(sub)
			}
			if fnIf, ok := node["Fn::If"].([]any); ok && len(fnIf) == 3 {
				left := worstCaseRenderedValue(fnIf[1])
				right := worstCaseRenderedValue(fnIf[2])
				lb, _ := json.Marshal(left)
				rb, _ := json.Marshal(right)
				if len(rb) > len(lb) {
					return right
				}
				return left
			}
			if join, ok := node["Fn::Join"].([]any); ok && len(join) == 2 {
				sep, _ := join[0].(string)
				if parts, ok := join[1].([]any); ok {
					rendered := make([]string, len(parts))
					for i, part := range parts {
						rendered[i] = fmt.Sprint(worstCaseRenderedValue(part))
					}
					return strings.Join(rendered, sep)
				}
			}
			for _, fn := range []string{"Fn::GetAtt", "Fn::ImportValue", "Fn::FindInMap", "Fn::Select", "Fn::GetAZs", "Fn::Base64"} {
				if _, exists := node[fn]; exists {
					return strings.Repeat("a", worstCaseIntrinsicLen)
				}
			}
		}
		out := make(map[string]any, len(node))
		for k, val := range node {
			out[k] = worstCaseRenderedValue(val)
		}
		return out
	default:
		return v
	}
}

func renderWorstCaseSub(sub any) string {
	var pattern string
	vars := map[string]string{}
	switch s := sub.(type) {
	case string:
		pattern = s
	case []any:
		if len(s) > 0 {
			pattern, _ = s[0].(string)
		}
		if len(s) > 1 {
			if rawVars, ok := s[1].(map[string]any); ok {
				for k, v := range rawVars {
					vars[k] = fmt.Sprint(worstCaseRenderedValue(v))
				}
			}
		}
	}
	expanded := subVarPattern.ReplaceAllStringFunc(pattern, func(match string) string {
		key := match[2 : len(match)-1]
		if val, ok := vars[key]; ok {
			return val
		}
		return worstCaseRefString(key)
	})
	return expandSecretResolves(expanded)
}

func expandSecretResolves(s string) string {
	return secretResolvePattern.ReplaceAllStringFunc(s, func(match string) string {
		if strings.Contains(match, ":SecretString:input_") {
			return strings.Repeat("v", 64)
		}
		return strings.Repeat("i", 26)
	})
}

func worstCaseRefString(name string) string {
	switch name {
	case "AWS::Partition":
		return "aws-us-gov"
	case "AWS::Region":
		return "ap-southeast-3"
	case "AWS::AccountId":
		return "012345678901"
	case "AWS::StackName":
		return strings.Repeat("s", 64)
	case MarketplaceSecretParam:
		return "arn:aws-us-gov:secretsmanager:ap-southeast-3:012345678901:secret:marketplace-deployment!prod-0123456789abcdef0/NuonInstallSecretArn-0123456789abcdef-XXXXXX"
	case workloadBoundaryID:
		return renderWorstCaseSub(workloadBoundaryARN()["Fn::Sub"])
	default:
		if boundary, ok := strings.CutPrefix(name, "WorkloadBoundary"); ok {
			return renderWorstCaseSub(workloadBoundaryNamedARN(strings.ToLower(boundary))["Fn::Sub"])
		}
		if strings.Contains(strings.ToLower(name), "bucket") {
			return strings.Repeat("b", 63)
		}
		return strings.Repeat("x", 64)
	}
}

// worstCaseIntrinsicLen bounds what an attribute or lookup renders to in a policy,
// such as a role or bucket ARN with a long path.
const worstCaseIntrinsicLen = 160

type parsedAllowStmt struct {
	actions   []string
	resources []any
	condition map[string]any
}

// compactBoundaryStatements merges the roles' allow statements into as few statements
// as fit an IAM managed policy. Merging is exact except inside the install's own
// namespace: actions are only widened (svc:*, prefix wildcards on write verbs) on
// resources whose ARN names the install, or under a condition that pins the install.
// Get is never folded, because some Get actions return data (s3:GetObject,
// secretsmanager:GetSecretValue).
func compactBoundaryStatements(raw []any) ([]any, error) {
	parsed := make([]parsedAllowStmt, 0, len(raw))
	for _, item := range raw {
		stmt, ok := item.(map[string]any)
		if !ok {
			continue
		}
		for _, key := range []string{"NotAction", "NotResource", "NotPrincipal"} {
			if _, exists := stmt[key]; exists {
				return nil, fmt.Errorf("a role policy statement uses %s, which a Marketplace workload boundary cannot express: list the actions and resources it allows instead", key)
			}
		}
		actions := extractStringList(stmt["Action"])
		resources := extractAnyList(stmt["Resource"])
		if len(actions) == 0 || len(resources) == 0 {
			continue
		}
		var cond map[string]any
		if c, ok := stmt["Condition"].(map[string]any); ok && len(c) > 0 {
			cond = c
		}
		parsed = append(parsed, parsedAllowStmt{
			actions:   actions,
			resources: resources,
			condition: cond,
		})
	}

	uncondStarSet := map[string]bool{}
	type scopedEntry struct {
		resource any
		actions  map[string]bool
	}
	scopedByKey := map[string]*scopedEntry{}
	var conditioned []parsedAllowStmt

	for _, st := range parsed {
		if st.condition != nil {
			conditioned = append(conditioned, st)
			continue
		}
		for _, r := range st.resources {
			if s, ok := r.(string); ok && s == "*" {
				for _, a := range st.actions {
					uncondStarSet[a] = true
				}
				continue
			}
			rk := canonicalJSONKey(r)
			entry, exists := scopedByKey[rk]
			if !exists {
				entry = &scopedEntry{resource: r, actions: map[string]bool{}}
				scopedByKey[rk] = entry
			}
			for _, a := range st.actions {
				entry.actions[a] = true
			}
		}
	}

	starActions := compactUncondStarActions(uncondStarSet)
	coveredByStar := func(action string) bool {
		return actionCoveredByList(action, starActions)
	}

	var out []any
	if len(starActions) > 0 {
		out = append(out, buildAllowStatement(starActions, []any{"*"}, nil))
	}

	installActions := map[string]bool{}
	var installResources []any
	exactGroups := map[string][]any{}
	exactGroupActions := map[string][]string{}
	uncondResourceActions := map[string][]string{}

	for _, rk := range sortedKeys(scopedByKey) {
		entry := scopedByKey[rk]
		arnSvc := arnServiceOf(entry.resource)
		installScoped := isInstallScopedResource(entry.resource)
		var remaining []string
		for _, a := range sortedKeys(entry.actions) {
			if coveredByStar(a) {
				continue
			}
			uncondResourceActions[rk] = append(uncondResourceActions[rk], a)
			svc, _, ok := splitIAMAction(a)
			if ok && installScoped && svc != "iam" && arnSvc != "" && svc == arnSvc {
				installActions[a] = true
				installResources = append(installResources, entry.resource)
				continue
			}
			remaining = append(remaining, a)
		}
		if len(remaining) > 0 {
			compacted := compactExactActions(setFromSlice(remaining))
			gk := strings.Join(compacted, ",")
			exactGroupActions[gk] = compacted
			exactGroups[gk] = append(exactGroups[gk], entry.resource)
		}
	}

	if len(installActions) > 0 {
		out = append(out, buildAllowStatement(
			compactScopedActions(installActions),
			collapseInstallResources(installResources),
			nil,
		))
	}
	for _, gk := range sortedKeys(exactGroups) {
		out = append(out, buildAllowStatement(
			exactGroupActions[gk],
			collapseInstallResources(exactGroups[gk]),
			nil,
		))
	}

	coveredByUncondScoped := func(action string, resource any) bool {
		return actionCoveredByList(action, uncondResourceActions[canonicalJSONKey(resource)])
	}

	type singleEqGroup struct {
		action   string
		condKey  string
		values   map[string]bool
		resSlice []any
	}
	singleEqMerged := map[string]*singleEqGroup{}

	type condBucket struct {
		cond      map[string]any
		actions   map[string]bool
		resources []any
	}
	condBuckets := map[string]*condBucket{}

	for _, st := range conditioned {
		var acts []string
		for _, a := range st.actions {
			if coveredByStar(a) {
				continue
			}
			allResCovered := true
			for _, r := range st.resources {
				if !coveredByUncondScoped(a, r) {
					allResCovered = false
					break
				}
			}
			if !allResCovered {
				acts = append(acts, a)
			}
		}
		if len(acts) == 0 {
			continue
		}

		if len(acts) == 1 && allInstallScopedResources(st.resources) {
			if condKey, vals, ok := extractMergeableServiceCondition(st.condition); ok {
				mk := acts[0] + "|" + condKey
				grp, exists := singleEqMerged[mk]
				if !exists {
					grp = &singleEqGroup{
						action:  acts[0],
						condKey: condKey,
						values:  map[string]bool{},
					}
					singleEqMerged[mk] = grp
				}
				for _, v := range vals {
					grp.values[v] = true
				}
				grp.resSlice = append(grp.resSlice, st.resources...)
				continue
			}
		}

		resources := dedupeAnySlice(st.resources)
		ck := canonicalJSONKey(st.condition) + "|" + canonicalJSONKey(resources)
		b, exists := condBuckets[ck]
		if !exists {
			b = &condBucket{cond: st.condition, actions: map[string]bool{}, resources: resources}
			condBuckets[ck] = b
		}
		for _, a := range acts {
			b.actions[a] = true
		}
	}

	for _, mk := range sortedKeys(singleEqMerged) {
		grp := singleEqMerged[mk]
		vals := sortedKeys(grp.values)
		var condVal any = vals
		if len(vals) == 1 {
			condVal = vals[0]
		}
		out = append(out, buildAllowStatement(
			[]string{grp.action},
			collapseInstallResources(grp.resSlice),
			map[string]any{"StringEquals": map[string]any{grp.condKey: condVal}},
		))
	}

	// A statement pinned by several keys on "*" folds into a "*" statement pinned by
	// just one of them, only when that one key is an aws:ResourceTag key that alone pins
	// the install. The folded actions then apply to every resource the install tags
	// rather than the narrower set the extra keys selected, the same scope
	// compactScopedActions already widens to.
	singleKeyStarBuckets := map[string]*condBucket{}
	for _, ck := range sortedKeys(condBuckets) {
		b := condBuckets[ck]
		if !hasWildcardResource(b.resources) {
			continue
		}
		if k, valKey, ok := singleStringEqualsPair(b.cond); ok && isInstallScopedCondition(b.cond) {
			singleKeyStarBuckets[k+"="+valKey] = b
		}
	}
	for _, ck := range sortedKeys(condBuckets) {
		b := condBuckets[ck]
		if !hasWildcardResource(b.resources) {
			continue
		}
		eqMap, ok := onlyStringEqualsMap(b.cond)
		if !ok || len(eqMap) <= 1 {
			continue
		}
		for _, k := range sortedKeys(eqMap) {
			if parent, exists := singleKeyStarBuckets[k+"="+canonicalJSONKey(eqMap[k])]; exists && parent != b {
				for a := range b.actions {
					parent.actions[a] = true
				}
				delete(condBuckets, ck)
				break
			}
		}
	}

	for _, ck := range sortedKeys(condBuckets) {
		b := condBuckets[ck]
		actions := compactExactActions(b.actions)
		if isInstallScopedCondition(b.cond) {
			actions = compactScopedActions(b.actions)
		}
		resources := []any{"*"}
		if !hasWildcardResource(b.resources) {
			resources = collapseInstallResources(b.resources)
		}
		out = append(out, buildAllowStatement(actions, resources, b.cond))
	}

	return dropSubsumedStatements(out), nil
}

func allInstallScopedResources(resources []any) bool {
	for _, r := range resources {
		if !isInstallScopedResource(r) {
			return false
		}
	}
	return len(resources) > 0
}

const resourceTagKeyPrefix = "aws:ResourceTag/"

// isInstallScopedCondition reports whether a condition can only match resources that
// already carry the install's tag. It must be a StringEquals over aws:ResourceTag keys
// alone, with one key pinned to a single exact value naming the install. Anything the
// caller can supply or influence (aws:RequestTag, aws:PrincipalTag), and any wildcard
// operator, would not confine a widened action to the install.
func isInstallScopedCondition(cond map[string]any) bool {
	eq, ok := onlyStringEqualsMap(cond)
	if !ok {
		return false
	}
	pinned := false
	for key, v := range eq {
		if !strings.HasPrefix(key, resourceTagKeyPrefix) {
			return false
		}
		encoded := canonicalJSONKey(v)
		if _, isList := v.([]any); !isList && containsInstallPlaceholder(encoded) && !strings.ContainsAny(encoded, "*?") {
			pinned = true
		}
	}
	return pinned
}

func containsInstallPlaceholder(s string) bool {
	return findInstallPlaceholder(s) != ""
}

// dropSubsumedStatements removes an allow statement when a single unconditioned allow
// statement already grants all of its actions on all of its resources.
func dropSubsumedStatements(statements []any) []any {
	out := make([]any, 0, len(statements))
	for i, raw := range statements {
		stmt, ok := raw.(map[string]any)
		if !ok {
			out = append(out, raw)
			continue
		}
		subsumed := false
		for j, otherRaw := range statements {
			other, ok := otherRaw.(map[string]any)
			if !ok || i == j || other["Condition"] != nil {
				continue
			}
			if stmt["Condition"] == nil && j > i {
				continue
			}
			if statementCovers(other, stmt) {
				subsumed = true
				break
			}
		}
		if !subsumed {
			out = append(out, raw)
		}
	}
	return out
}

func statementCovers(general, specific map[string]any) bool {
	genActions := extractStringList(general["Action"])
	for _, a := range extractStringList(specific["Action"]) {
		covered := false
		for _, g := range genActions {
			if wildcardPatternCovers(strings.ToLower(g), strings.ToLower(a)) {
				covered = true
				break
			}
		}
		if !covered {
			return false
		}
	}
	genResources := extractAnyList(general["Resource"])
	for _, r := range extractAnyList(specific["Resource"]) {
		covered := false
		for _, g := range genResources {
			if resourceCovers(g, r) {
				covered = true
				break
			}
		}
		if !covered {
			return false
		}
	}
	return true
}

func resourceCovers(general, specific any) bool {
	if gs, ok := general.(string); ok && gs == "*" {
		return true
	}
	gPat, gVars, ok := extractARNPattern(general)
	if !ok {
		return canonicalJSONKey(general) == canonicalJSONKey(specific)
	}
	sPat, sVars, ok := extractARNPattern(specific)
	if !ok {
		return false
	}
	if gVars != nil && canonicalJSONKey(gVars) != canonicalJSONKey(sVars) {
		return false
	}
	if gVars == nil && sVars != nil && strings.Contains(gPat, "${") {
		return false
	}
	return wildcardPatternCovers(gPat, sPat)
}

// wildcardPatternCovers reports whether every string matched by specific is also matched
// by general. When specific has wildcards of its own, general may only use '*', so each of
// specific's wildcards lands inside one of general's.
func wildcardPatternCovers(general, specific string) bool {
	if general == specific {
		return true
	}
	if strings.ContainsAny(specific, "*?") && strings.Contains(general, "?") {
		return false
	}
	if strings.Contains(specific, "?") {
		return false
	}
	var b strings.Builder
	b.WriteString("^")
	for _, r := range general {
		switch r {
		case '*':
			b.WriteString(".*")
		case '?':
			b.WriteString(".")
		default:
			b.WriteString(regexp.QuoteMeta(string(r)))
		}
	}
	b.WriteString("$")
	re, err := regexp.Compile(b.String())
	return err == nil && re.MatchString(specific)
}

func compactUncondStarActions(actions map[string]bool) []string {
	if len(actions) == 0 {
		return nil
	}
	if actions["*"] {
		return []string{"*"}
	}
	fullWildcardSvc := map[string]bool{}
	for a := range actions {
		svc, verb, ok := splitIAMAction(a)
		if ok && verb == "*" {
			fullWildcardSvc[svc] = true
		}
	}

	readBuckets := map[string][]string{}
	keep := map[string]bool{}
	for a := range actions {
		svc, verb, ok := splitIAMAction(a)
		if !ok {
			keep[a] = true
			continue
		}
		if fullWildcardSvc[svc] {
			keep[svc+":*"] = true
			continue
		}
		matchedPrefix := ""
		for _, pfx := range []string{"Describe", "List", "Get"} {
			if strings.HasPrefix(verb, pfx) {
				matchedPrefix = pfx
				break
			}
		}
		if matchedPrefix != "" {
			bk := svc + ":" + matchedPrefix
			readBuckets[bk] = append(readBuckets[bk], a)
		} else {
			keep[a] = true
		}
	}

	for bk, list := range readBuckets {
		hasPrefixWild := false
		for _, a := range list {
			if a == bk+"*" {
				hasPrefixWild = true
				break
			}
		}
		// List and Describe only return metadata; some Get actions return data
		// (s3:GetObject, secretsmanager:GetSecretValue), so Get stays exact.
		metadataOnly := !strings.HasSuffix(bk, ":Get")
		if hasPrefixWild || metadataOnly {
			keep[bk+"*"] = true
		} else {
			keep = addAll(keep, list)
		}
	}
	return sortedKeys(keep)
}

func compactScopedActions(actions map[string]bool) []string {
	if actions["*"] {
		return []string{"*"}
	}
	bySvc := map[string][]string{}
	keep := map[string]bool{}
	for a := range actions {
		svc, _, ok := splitIAMAction(a)
		if !ok {
			keep[a] = true
			continue
		}
		bySvc[svc] = append(bySvc[svc], a)
	}
	for svc, list := range bySvc {
		if svc == "iam" {
			compactIAMVerbPrefixes(list, keep)
			continue
		}
		hasWild := false
		for _, a := range list {
			if a == svc+":*" {
				hasWild = true
				break
			}
		}
		if len(list) >= 2 || hasWild {
			keep[svc+":*"] = true
		} else {
			keep[list[0]] = true
		}
	}
	return sortedKeys(keep)
}

// compactExactActions folds only List and Describe, which return metadata, and IAM
// verbs that compactIAMVerbPrefixes treats as equivalent. Nothing else is widened.
func compactExactActions(actions map[string]bool) []string {
	if actions["*"] {
		return []string{"*"}
	}
	keep := map[string]bool{}
	var iamActions []string
	for _, a := range sortedKeys(actions) {
		svc, verb, ok := splitIAMAction(a)
		switch {
		case !ok || verb == "*":
			keep[a] = true
		case svc == "iam":
			iamActions = append(iamActions, a)
		case strings.HasPrefix(verb, "Describe"):
			keep[svc+":Describe*"] = true
		case strings.HasPrefix(verb, "List"):
			keep[svc+":List*"] = true
		default:
			keep[a] = true
		}
	}
	compactIAMVerbPrefixes(iamActions, keep)
	for _, a := range sortedKeys(keep) {
		svc, verb, ok := splitIAMAction(a)
		if ok && verb != "*" && keep[svc+":*"] {
			delete(keep, a)
		}
	}
	return sortedKeys(keep)
}

func addAll(set map[string]bool, items []string) map[string]bool {
	for _, item := range items {
		set[item] = true
	}
	return set
}

// isNamedResource reports whether an ARN pins part of the resource name, as opposed to
// matching every resource of its type (instance/*, function:*, *).
func isNamedResource(r any) bool {
	pattern, _, ok := extractARNPattern(r)
	if !ok {
		return false
	}
	parts := splitARN(pattern, 6)
	if len(parts) < 6 {
		return false
	}
	if findInstallPlaceholder(parts[5]) != "" {
		return true
	}
	name := parts[5]
	if i := strings.IndexAny(name, "/:"); i >= 0 {
		name = name[i+1:]
	}
	return strings.Trim(name, "*/:?") != ""
}

func isInstallScopedResource(r any) bool {
	pattern, _, ok := extractARNPattern(r)
	if !ok {
		return false
	}
	parts := splitARN(pattern, 6)
	return len(parts) == 6 && findInstallPlaceholder(parts[5]) != ""
}

func compactIAMVerbPrefixes(actions []string, keep map[string]bool) {
	buckets := map[string][]string{}
	for _, a := range actions {
		_, verb, ok := splitIAMAction(a)
		if !ok {
			keep[a] = true
			continue
		}
		matched := ""
		// Delete is never folded: iam:Delete* includes DeleteRolePermissionsBoundary.
		for _, pfx := range []string{"CreatePolicy", "Tag", "Untag", "UpdateRole", "Get", "List"} {
			if strings.HasPrefix(verb, pfx) {
				matched = pfx
				break
			}
		}
		if matched != "" {
			buckets[matched] = append(buckets[matched], a)
		} else {
			keep[a] = true
		}
	}
	for pfx, list := range buckets {
		if len(list) >= 2 {
			keep["iam:"+pfx+"*"] = true
		} else {
			keep[list[0]] = true
		}
	}
}

func hasWildcardResource(resources []any) bool {
	for _, r := range resources {
		if s, ok := r.(string); ok && s == "*" {
			return true
		}
	}
	return false
}

type installARNGroup struct {
	prefix    string
	token     string
	varsMap   map[string]any
	originals []any
	rests     []string
}

func collapseInstallResources(resources []any) []any {
	deduped := dedupeAnySlice(resources)
	groups := map[string]*installARNGroup{}
	var passthrough []any

	for _, r := range deduped {
		pattern, varsMap, ok := extractARNPattern(r)
		if !ok {
			passthrough = append(passthrough, r)
			continue
		}
		parts := splitARN(pattern, 6)
		if len(parts) < 6 {
			passthrough = append(passthrough, r)
			continue
		}
		token := findInstallPlaceholder(parts[5])
		if token == "" {
			passthrough = append(passthrough, r)
			continue
		}
		prefix := strings.Join(parts[:5], ":")
		gk := prefix + "|" + token + "|" + canonicalJSONKey(varsMap)
		grp, exists := groups[gk]
		if !exists {
			grp = &installARNGroup{prefix: prefix, token: token, varsMap: varsMap}
			groups[gk] = grp
		}
		grp.originals = append(grp.originals, r)
		grp.rests = append(grp.rests, parts[5])
	}

	out := append([]any{}, passthrough...)
	for _, gk := range sortedKeys(groups) {
		grp := groups[gk]
		if len(grp.originals) == 1 {
			out = append(out, grp.originals[0])
			continue
		}
		commonType := sharedResourceTypePrefix(grp.rests, grp.token)
		var collapsedPattern string
		if commonType != "" {
			collapsedPattern = grp.prefix + ":" + commonType + "/*" + grp.token + "*"
		} else {
			collapsedPattern = grp.prefix + ":*" + grp.token + "*"
		}
		if grp.varsMap != nil {
			out = append(out, map[string]any{"Fn::Sub": []any{collapsedPattern, grp.varsMap}})
		} else if strings.Contains(collapsedPattern, "${") {
			out = append(out, map[string]any{"Fn::Sub": collapsedPattern})
		} else {
			out = append(out, collapsedPattern)
		}
	}
	return dedupeAnySlice(out)
}

func sharedResourceTypePrefix(rests []string, token string) string {
	common := ""
	for i, rest := range rests {
		slash := strings.IndexByte(rest, '/')
		if slash <= 0 {
			return ""
		}
		head := rest[:slash]
		if strings.Contains(head, token) || strings.Contains(head, "*") {
			return ""
		}
		if i == 0 {
			common = head
		} else if head != common {
			return ""
		}
	}
	return common
}

// splitARN splits an ARN into at most n fields on the colons between them, skipping
// colons inside substitutions such as ${AWS::Region}.
func splitARN(pattern string, n int) []string {
	var parts []string
	depth, start := 0, 0
	for i := 0; i < len(pattern); i++ {
		switch {
		case strings.HasPrefix(pattern[i:], "${"):
			depth++
			i++
		case pattern[i] == '}' && depth > 0:
			depth--
		case pattern[i] == ':' && depth == 0 && len(parts) < n-1:
			parts = append(parts, pattern[start:i])
			start = i + 1
		}
	}
	return append(parts, pattern[start:])
}

func findInstallPlaceholder(rest string) string {
	for _, candidate := range []string{"${MarketplaceInstallId}", "${AWS::StackName}"} {
		if strings.Contains(rest, candidate) {
			return candidate
		}
	}
	return ""
}

func extractARNPattern(r any) (string, map[string]any, bool) {
	switch node := r.(type) {
	case string:
		if strings.HasPrefix(node, "arn:") {
			return node, nil, true
		}
	case map[string]any:
		if len(node) != 1 {
			return "", nil, false
		}
		switch sub := node["Fn::Sub"].(type) {
		case string:
			if strings.HasPrefix(sub, "arn:") {
				return sub, nil, true
			}
		case []any:
			if len(sub) == 2 {
				pat, ok1 := sub[0].(string)
				vars, ok2 := sub[1].(map[string]any)
				if ok1 && ok2 && strings.HasPrefix(pat, "arn:") {
					return pat, vars, true
				}
			}
		}
	}
	return "", nil, false
}

func arnServiceOf(r any) string {
	pat, _, ok := extractARNPattern(r)
	if !ok {
		return ""
	}
	parts := splitARN(pat, 4)
	if len(parts) < 3 || strings.Contains(parts[2], "$") || parts[2] == "*" {
		return ""
	}
	return parts[2]
}

func extractMergeableServiceCondition(cond map[string]any) (string, []string, bool) {
	eq, ok := onlyStringEqualsMap(cond)
	if !ok || len(eq) != 1 {
		return "", nil, false
	}
	for _, key := range []string{"iam:PassedToService", "iam:AWSServiceName"} {
		if raw, exists := eq[key]; exists {
			vals := extractStringList(raw)
			if len(vals) > 0 {
				return key, vals, true
			}
		}
	}
	return "", nil, false
}

func onlyStringEqualsMap(cond map[string]any) (map[string]any, bool) {
	if len(cond) != 1 {
		return nil, false
	}
	eq, ok := cond["StringEquals"].(map[string]any)
	if !ok || len(eq) == 0 {
		return nil, false
	}
	return eq, true
}

func singleStringEqualsPair(cond map[string]any) (string, string, bool) {
	eq, ok := onlyStringEqualsMap(cond)
	if !ok || len(eq) != 1 {
		return "", "", false
	}
	for k, v := range eq {
		return k, canonicalJSONKey(v), true
	}
	return "", "", false
}

func actionCoveredByList(action string, patterns []string) bool {
	for _, p := range patterns {
		if wildcardPatternCovers(strings.ToLower(p), strings.ToLower(action)) {
			return true
		}
	}
	return false
}

func buildAllowStatement(actions []string, resources []any, cond map[string]any) map[string]any {
	stmt := map[string]any{
		"Effect": "Allow",
	}
	if len(actions) == 1 {
		stmt["Action"] = actions[0]
	} else {
		stmt["Action"] = actions
	}
	if len(resources) == 1 {
		stmt["Resource"] = resources[0]
	} else {
		stmt["Resource"] = resources
	}
	if len(cond) > 0 {
		stmt["Condition"] = cond
	}
	return stmt
}

func splitIAMAction(a string) (string, string, bool) {
	idx := strings.IndexByte(a, ':')
	if idx <= 0 || idx >= len(a)-1 {
		return "", "", false
	}
	return a[:idx], a[idx+1:], true
}

func extractStringList(v any) []string {
	switch val := v.(type) {
	case string:
		return []string{val}
	case []string:
		return append([]string{}, val...)
	case []any:
		out := make([]string, 0, len(val))
		for _, item := range val {
			if s, ok := item.(string); ok {
				out = append(out, s)
			}
		}
		return out
	default:
		return nil
	}
}

func extractAnyList(v any) []any {
	if v == nil {
		return nil
	}
	if slice, ok := v.([]any); ok {
		return slice
	}
	if sSlice, ok := v.([]string); ok {
		out := make([]any, len(sSlice))
		for i, s := range sSlice {
			out[i] = s
		}
		return out
	}
	return []any{v}
}

func setFromSlice(items []string) map[string]bool {
	m := make(map[string]bool, len(items))
	for _, s := range items {
		m[s] = true
	}
	return m
}

func dedupeAnySlice(items []any) []any {
	seen := map[string]bool{}
	keys := make([]string, 0, len(items))
	byKey := map[string]any{}
	for _, item := range items {
		k := canonicalJSONKey(item)
		if seen[k] {
			continue
		}
		seen[k] = true
		keys = append(keys, k)
		byKey[k] = item
	}
	sort.Strings(keys)
	out := make([]any, len(keys))
	for i, k := range keys {
		out[i] = byKey[k]
	}
	return out
}

func canonicalJSONKey(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprint(v)
	}
	return string(b)
}

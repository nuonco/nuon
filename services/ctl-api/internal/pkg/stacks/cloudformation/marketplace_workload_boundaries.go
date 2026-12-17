package cloudformation

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"
)

// WorkloadBoundary is a permissions boundary the vendor declares for the roles its
// Terraform creates.
type WorkloadBoundary struct {
	Name     string
	Contents string
}

// WorkloadBoundaryVPC stands for the install's VPC ID in a declared boundary, which the
// template only knows as an output of the VPC stack.
const WorkloadBoundaryVPC = "${nuon:VpcId}"

const runnerGuardID = "RunnerGuard"

var (
	workloadBoundaryNamePattern = regexp.MustCompile(`^[a-z][a-z0-9]{0,15}$`)

	boundaryRoleActions = []string{
		"iam:CreateRole", "iam:CreateUser",
		"iam:PutRolePermissionsBoundary", "iam:PutUserPermissionsBoundary",
	}
	protectedIAMActions = []string{
		"iam:AttachRolePolicy", "iam:CreatePolicyVersion", "iam:DeletePolicy*",
		"iam:DeleteRole*", "iam:DetachRolePolicy", "iam:PassRole", "iam:PutRole*",
		"iam:SetDefaultPolicyVersion", "iam:TagRole", "iam:UntagRole", "iam:Update*",
		"sts:AssumeRole",
	}
	protectedLambdaActions = []string{
		"lambda:UpdateFunction*", "lambda:PublishVersion", "lambda:*Alias",
		"lambda:AddPermission", "lambda:RemovePermission", "lambda:PutResourcePolicy", "lambda:DeleteResourcePolicy", "lambda:DeleteFunction*",
		"lambda:PutFunction*", "lambda:Invoke*",
	}
	protectedStackActions = []string{
		"cloudformation:CancelUpdateStack", "cloudformation:ContinueUpdateRollback",
		"cloudformation:CreateChangeSet", "cloudformation:DeleteStack",
		"cloudformation:ExecuteChangeSet", "cloudformation:SetStackPolicy",
		"cloudformation:UpdateStack", "cloudformation:UpdateTerminationProtection",
	}
)

// boundaryRegionalActions are writes and data reads a cluster or function role needs that
// AWS cannot confine to the install. A declared boundary may allow them in the stack region
// only. Everything else has to name the install, or pin it in a condition.
var boundaryRegionalActions = map[string]string{
	"arc-zonal-shift:getmanagedresource":        "Karpenter reads whether traffic is shifted away from a zone",
	"ec2:assignprivateipaddresses":              "the node manages addresses on its own primary interface, which carries no install tag",
	"ec2:unassignprivateipaddresses":            "the node manages addresses on its own primary interface, which carries no install tag",
	"ec2:createnetworkinterface":                "EKS nodes and Lambda functions create interfaces before they can be tagged",
	"ec2:deletenetworkinterface":                "Lambda deletes the interfaces it created, which carry no install tag",
	"ec2:attachnetworkinterface":                "the node attaches interfaces it created to itself",
	"ec2:detachnetworkinterface":                "the node detaches interfaces it created from itself",
	"ec2:modifynetworkinterfaceattribute":       "the node configures interfaces it created",
	"lambda:createmicrovmimage":                 "AWS authorizes the create before the image has a name or a tag",
	"lambda:passnetworkconnector":               "a connector ARN holds a generated ID, and the action has no resource type or tag condition",
	"logs:createloggroup":                       "a function writes to its own log group, which Lambda names after the function",
	"logs:createlogstream":                      "a function writes to its own log group, which Lambda names after the function",
	"logs:putlogevents":                         "a function writes to its own log group, which Lambda names after the function",
	"rds-db:connect":                            "a database user ARN holds the generated cluster ID, not a name or a tag",
	"ssm:getdeployablepatchsnapshotforinstance": "the SSM agent acts on the instance it runs on",
	"ssm:getmanifest":                           "the SSM agent reads public package manifests",
	"ssm:putcomplianceitems":                    "the SSM agent reports on the instance it runs on",
	"ssm:putconfigurepackageresult":             "the SSM agent reports on the instance it runs on",
	"ssm:putinventory":                          "the SSM agent reports on the instance it runs on",
	"ssm:updateassociationstatus":               "the SSM agent reports on the instance it runs on",
	"ssm:updateinstanceassociationstatus":       "the SSM agent reports on the instance it runs on",
	"ssm:updateinstanceinformation":             "the SSM agent reports on the instance it runs on",
	"ssmmessages:createcontrolchannel":          "the SSM agent opens channels for the instance it runs on",
	"ssmmessages:createdatachannel":             "the SSM agent opens channels for the instance it runs on",
	"ssmmessages:opencontrolchannel":            "the SSM agent opens channels for the instance it runs on",
	"ssmmessages:opendatachannel":               "the SSM agent opens channels for the instance it runs on",
	"ec2messages:acknowledgemessage":            "the SSM agent reads messages for the instance it runs on",
	"ec2messages:deletemessage":                 "the SSM agent reads messages for the instance it runs on",
	"ec2messages:failmessage":                   "the SSM agent reads messages for the instance it runs on",
	"ec2messages:getendpoint":                   "the SSM agent reads messages for the instance it runs on",
	"ec2messages:getmessages":                   "the SSM agent reads messages for the instance it runs on",
	"ec2messages:sendreply":                     "the SSM agent reads messages for the instance it runs on",
}

// boundaryImagePullActions may reach any repository in any account and region: AWS
// Marketplace serves images from its own account in us-east-1, and EKS add-ons from
// accounts that differ by region. Another account's repository policy still has to allow it.
var boundaryImagePullActions = map[string]bool{
	"ecr:batchchecklayeravailability": true, "ecr:batchgetimage": true, "ecr:getdownloadurlforlayer": true,
}

var boundaryVolumeActions = map[string]bool{
	"ec2:attachvolume": true, "ec2:deletetags": true, "ec2:enablefastsnapshotrestores": true,
	"ec2:locksnapshot": true, "ec2:createsnapshot": true, "ec2:createvolume": true, "ec2:deletesnapshot": true,
	"ec2:deletevolume": true, "ec2:detachvolume": true, "ec2:modifyvolume": true,
}

// boundaryTypedActions may reach beyond the install only on one resource type.
var boundaryTypedActions = map[string][]string{
	"ec2:createtags":       {"network-interface/*"},
	"logs:createloggroup":  {"log-group:/aws/lambda/"},
	"logs:createlogstream": {"log-group:/aws/lambda/"},
	"logs:putlogevents":    {"log-group:/aws/lambda/"},
	"ssm:getdocument":      {"document/AWS-"},
	"ssm:getparameter":     {"parameter/aws/service/"},
	"ec2:runinstances":     {"image/*", "snapshot/*"},
	"ec2:createfleet":      {"image/*", "snapshot/*"},
}

// boundaryIAMActions are the only IAM writes a declared boundary may allow. Roles it caps
// must never create or change roles, users or policies.
var boundaryIAMActions = map[string]bool{
	"iam:passrole":                      true,
	"iam:createinstanceprofile":         true,
	"iam:deleteinstanceprofile":         true,
	"iam:addroletoinstanceprofile":      true,
	"iam:removerolefrominstanceprofile": true,
	"iam:taginstanceprofile":            true,
}

func workloadBoundaryLogicalID(name string) string {
	return "WorkloadBoundary" + strings.ToUpper(name[:1]) + name[1:]
}

// workloadBoundaryNamedARN is a boundary's ARN built from its name, for references inside
// the boundaries, where a Ref would be a circular dependency.
func workloadBoundaryNamedARN(name string) map[string]any {
	return map[string]any{
		"Fn::Sub": "arn:${AWS::Partition}:iam::${AWS::AccountId}:policy/${AWS::StackName}-boundary-" + name,
	}
}

// addDeclaredWorkloadBoundaries runs before install identities become dynamic references,
// with the runner policies already scoped.
func addDeclaredWorkloadBoundaries(resources map[string]any, boundaries []WorkloadBoundary, install, installTagKey string) error {
	seen := map[string]bool{}
	for _, b := range boundaries {
		if !workloadBoundaryNamePattern.MatchString(b.Name) || seen[b.Name] {
			return fmt.Errorf("workload boundary name %q must be unique, start with a letter and use at most 16 lowercase letters and digits", b.Name)
		}
		seen[b.Name] = true
		id := workloadBoundaryLogicalID(b.Name)
		if _, exists := resources[id]; exists {
			return fmt.Errorf("template already defines %s", id)
		}
		statements, err := checkWorkloadBoundary(b, install, installTagKey)
		if err != nil {
			return err
		}
		resources[id] = map[string]any{
			"Type": "AWS::IAM::ManagedPolicy",
			"Properties": map[string]any{
				"Description":       fmt.Sprintf("Permissions boundary for the %s roles this install creates.", b.Name),
				"ManagedPolicyName": map[string]any{"Fn::Sub": "${AWS::StackName}-boundary-" + b.Name},
				"PolicyDocument":    map[string]any{"Version": "2012-10-17", "Statement": statements},
			},
		}
	}
	return nil
}

type boundaryChecker struct {
	scoper policyScoper
}

func checkWorkloadBoundary(b WorkloadBoundary, install, installTagKey string) ([]any, error) {
	var doc map[string]any
	if err := json.Unmarshal([]byte(b.Contents), &doc); err != nil {
		return nil, fmt.Errorf("workload boundary %q is not a JSON policy document: %w", b.Name, err)
	}
	var raw []any
	switch s := doc["Statement"].(type) {
	case []any:
		raw = s
	case map[string]any:
		raw = []any{s}
	}
	if len(raw) == 0 {
		return nil, fmt.Errorf("workload boundary %q has no statements", b.Name)
	}

	c := boundaryChecker{scoper: policyScoper{install: install, installTagKey: installTagKey}}
	var out []any
	var problems []string
	for i, item := range raw {
		stmt, ok := item.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("workload boundary %q statement %d is not an object", b.Name, i+1)
		}
		where := fmt.Sprintf("statement %d", i+1)
		if sid, ok := stmt["Sid"].(string); ok && sid != "" {
			where = sid
		}
		fixed, found := c.check(stmt)
		for _, p := range found {
			problems = append(problems, fmt.Sprintf("  - %s: %s", where, p))
		}
		out = append(out, fixed...)
	}
	if len(problems) > 0 {
		sort.Strings(problems)
		return nil, fmt.Errorf("workload boundary %q reaches beyond the install. Name the install in each Resource, or pin it with a condition on aws:ResourceTag/%s = {{.nuon.install.id}}:\n%s",
			b.Name, installTagKey, strings.Join(problems, "\n"))
	}
	return out, nil
}

// check returns the statement with its accounts and region filled in, and what it grants
// beyond the install.
func (c boundaryChecker) check(stmt map[string]any) ([]any, []string) {
	for _, key := range []string{"NotAction", "NotResource", "Principal", "NotPrincipal"} {
		if _, ok := stmt[key]; ok {
			return nil, []string{key + " is not allowed in a workload boundary"}
		}
	}
	out := make(map[string]any, len(stmt))
	for k, v := range stmt {
		out[k] = v
	}
	cond, _ := stmt["Condition"].(map[string]any)
	if len(cond) > 0 {
		cond, _ = substituteVPC(fixConditionAccounts(cond)).(map[string]any)
		out["Condition"] = cond
	}
	resources := append([]any{}, extractAnyList(stmt["Resource"])...)
	if !onlyImagePulls(extractStringList(stmt["Action"])) {
		resources = fixResourceAccounts(resources)
	}
	for i, r := range resources {
		resources[i] = substituteVPC(r)
	}
	out["Resource"] = resources
	switch stmt["Effect"] {
	case "Deny":
		return []any{out}, nil
	case "Allow":
	default:
		return nil, []string{"Effect must be Allow or Deny"}
	}
	if len(resources) == 0 {
		return nil, []string{"has no Resource"}
	}

	pinnedResource := c.scoper.conditionPinsInstallResourceTag(cond)
	pinnedRequest := c.scoper.conditionPinsInstallRequestTag(cond)
	pinnedVPC := conditionEquals(cond, "ec2:Vpc", isInstallVPC)
	var problems []string
	var keep, regional []string
	for _, action := range extractStringList(stmt["Action"]) {
		reason, needsRegion := c.checkAction(action, resources, cond, pinnedResource, pinnedRequest, pinnedVPC)
		switch {
		case reason != "":
			problems = append(problems, action+" "+reason)
		case needsRegion:
			regional = append(regional, action)
		default:
			keep = append(keep, action)
		}
	}
	if len(keep)+len(regional) == 0 && len(problems) == 0 {
		return nil, []string{"has no Action"}
	}
	var statements []any
	if len(keep) > 0 {
		s := copyStatement(out)
		s["Action"] = actionValue(keep)
		statements = append(statements, s)
	}
	if len(regional) > 0 {
		s := copyStatement(out)
		s["Action"] = actionValue(regional)
		inRegion := make([]any, len(resources))
		everywhere := false
		for i, r := range resources {
			inRegion[i] = pinRegion(r)
			everywhere = everywhere || r == "*"
		}
		s["Resource"] = inRegion
		if everywhere {
			s["Condition"] = regionCondition(cond)
		}
		if sid, ok := out["Sid"].(string); ok && len(keep) > 0 {
			s["Sid"] = sid + "Regional"
		}
		statements = append(statements, s)
	}
	return statements, problems
}

func (c boundaryChecker) checkAction(action string, resources []any, cond map[string]any, pinnedResource, pinnedRequest, pinnedVPC bool) (string, bool) {
	svc, verb, ok := splitIAMAction(action)
	if !ok || strings.ContainsAny(svc, "*?") {
		return "must name one service", false
	}
	svc = strings.ToLower(svc)
	key := svc + ":" + strings.ToLower(verb)
	if strings.ContainsAny(verb, "*?") && verb != "Describe*" && verb != "List*" {
		return "must be listed explicitly; only Describe* and List* may use a wildcard", false
	}

	named := true
	for _, r := range resources {
		_, broad := c.scoper.broadResource(r)
		named = named && !broad && strings.Contains(canonicalJSONKey(r), c.scoper.install)
	}

	switch svc {
	case "iam":
		if isReadVerb(verb) {
			return "", false
		}
		if !boundaryIAMActions[key] {
			return "creates or changes IAM identities or policies, which roles the install creates must not do", false
		}
		if !named {
			return "must name the install in every Resource", false
		}
		if key == "iam:passrole" && !conditionStringEquals(cond, "iam:PassedToService", isAWSServicePrincipal) {
			return "needs a StringEquals iam:PassedToService condition naming an AWS service", false
		}
		return "", false
	case "sts":
		if key != "sts:getcalleridentity" {
			return "is not allowed in a workload boundary", false
		}
		return "", false
	}

	if named || pinnedResource || (svc == "ec2" && pinnedVPC) || pinnedVolumeAction(key, resources, cond) || pinnedFunctionAction(svc, resources, cond) {
		return "", false
	}
	plan, reason := planAction(action)
	if pinnedRequest && reason == "" && slices.Contains(plan.kinds, scopeRequestTag) && createsOnly(key, resources) {
		return "", plan.regional
	}
	if boundaryImagePullActions[key] {
		return "", false
	}
	if key == "ec2:createtags" && conditionEquals(cond, "ec2:CreateAction", func(any) bool { return true }) {
		return "", false
	}
	if key == "rds-db:connect" {
		if isNamedRDSDBUser(resources) {
			return "", true
		}
		return "reaches beyond the install", false
	}
	if types, ok := boundaryTypedActions[key]; ok && resourcesOfType(resources, types) {
		_, regional := boundaryRegionalActions[key]
		return "", regional || key == "ec2:createtags"
	} else if ok {
		return "reaches beyond the install", false
	}
	if _, ok := boundaryRegionalActions[key]; ok {
		return "", true
	}
	if reason == "" && sameKinds(plan.kinds, readOnly) {
		return "", false
	}
	return "reaches beyond the install", false
}

func conditionStringEquals(cond map[string]any, key string, ok func(any) bool) bool {
	for op, raw := range cond {
		if !strings.EqualFold(op, "StringEquals") {
			continue
		}
		keys, _ := raw.(map[string]any)
		for k, v := range keys {
			if !strings.EqualFold(k, key) {
				continue
			}
			values := extractAnyList(v)
			pass := len(values) > 0
			for _, item := range values {
				pass = pass && ok(item)
			}
			if pass {
				return true
			}
		}
	}
	return false
}

func isAWSServicePrincipal(v any) bool {
	s, ok := v.(string)
	if !ok || strings.ContainsAny(s, "*?") {
		return false
	}
	return strings.HasSuffix(strings.ToLower(s), ".amazonaws.com") && len(s) > len(".amazonaws.com")
}

func isNamedRDSDBUser(resources []any) bool {
	for _, r := range resources {
		pattern, _, ok := extractARNPattern(r)
		if !ok {
			return false
		}
		parts := splitARN(pattern, 6)
		if len(parts) < 6 {
			return false
		}
		rest, ok := strings.CutPrefix(parts[5], "dbuser:")
		if !ok {
			return false
		}
		cluster, user, ok := strings.Cut(rest, "/")
		if !ok || cluster == "" || user == "" || strings.ContainsAny(user, "*?") {
			return false
		}
	}
	return len(resources) > 0
}

// conditionEquals reports whether a condition requires key to equal values that all pass ok.
func conditionEquals(cond map[string]any, key string, ok func(any) bool) bool {
	for op, raw := range cond {
		switch strings.ToLower(op) {
		case "stringequals", "arnequals":
		default:
			continue
		}
		keys, _ := raw.(map[string]any)
		for k, v := range keys {
			if !strings.EqualFold(k, key) {
				continue
			}
			values := extractAnyList(v)
			pass := len(values) > 0
			for _, item := range values {
				pass = pass && ok(item)
			}
			if pass {
				return true
			}
		}
	}
	return false
}

func isInstallVPC(v any) bool {
	return strings.Contains(canonicalJSONKey(v), "Outputs.VPC")
}

// boundaryCopyCreates are the creates that read an existing disk, and the resource they make.
// A request tag says nothing about the source, so a statement that also reached the source
// would let the role copy any volume or snapshot in the account.
var boundaryCopyCreates = map[string][]string{
	"ec2:copyimage":       {"image/*"},
	"ec2:copysnapshot":    {"snapshot/*"},
	"ec2:copyvolumes":     {"volume/*"},
	"ec2:createimage":     {"image/*"},
	"ec2:createsnapshot":  {"snapshot/*"},
	"ec2:createsnapshots": {"snapshot/*"},
	"ec2:createvolume":    {"volume/*"},
}

func createsOnly(key string, resources []any) bool {
	created, copies := boundaryCopyCreates[key]
	return !copies || resourcesOfType(resources, created)
}

// pinnedVolumeAction accepts the tag the EBS CSI driver puts on every volume and snapshot
// it makes. The driver cannot add the install tag, and AWS scopes its managed policy the
// same way.
func pinnedVolumeAction(key string, resources []any, cond map[string]any) bool {
	if !boundaryVolumeActions[key] {
		return false
	}
	isTrue := func(v any) bool { return v == "true" }
	for _, k := range []string{"aws:ResourceTag/", "ec2:ResourceTag/"} {
		if conditionEquals(cond, k+"ebs.csi.aws.com/cluster", isTrue) {
			return true
		}
	}
	_, creates := boundaryCopyCreates[key]
	return creates && createsOnly(key, resources) && conditionEquals(cond, "aws:RequestTag/ebs.csi.aws.com/cluster", isTrue)
}

// pinnedFunctionAction accepts functions named by a pattern that does not hold the install
// ID, when the call must come from the install's VPC. It is the closest AWS allows for an
// app that names and tags functions per project: two installs of that app in one account
// can reach each other's functions, and no other function matches the pattern.
func pinnedFunctionAction(svc string, resources []any, cond map[string]any) bool {
	if svc != "lambda" || !conditionEquals(cond, "aws:SourceVpc", isInstallVPC) {
		return false
	}
	for _, r := range resources {
		pattern, _, ok := extractARNPattern(r)
		if !ok {
			return false
		}
		parts := splitARN(pattern, 7)
		if len(parts) < 7 || parts[5] != "function" {
			return false
		}
		name, _, _ := strings.Cut(parts[6], ":")
		if len(strings.Trim(name, "*?")) < 4 {
			return false
		}
	}
	return true
}

func onlyImagePulls(actions []string) bool {
	for _, a := range actions {
		if !boundaryImagePullActions[strings.ToLower(a)] {
			return false
		}
	}
	return len(actions) > 0
}

func resourcesOfType(resources []any, types []string) bool {
	for _, r := range resources {
		pattern, _, ok := extractARNPattern(r)
		if !ok {
			return false
		}
		parts := splitARN(pattern, 6)
		if len(parts) < 6 {
			return false
		}
		match := false
		for _, t := range types {
			match = match || strings.HasPrefix(parts[5], t)
		}
		if !match {
			return false
		}
	}
	return true
}

func pinRegion(r any) any {
	pattern, vars, ok := extractARNPattern(r)
	if !ok {
		return r
	}
	parts := splitARN(pattern, 6)
	if len(parts) < 6 || parts[3] != "*" {
		return r
	}
	parts[3] = "${AWS::Region}"
	body := strings.Join(parts, ":")
	if len(vars) > 0 {
		return map[string]any{"Fn::Sub": []any{body, vars}}
	}
	return map[string]any{"Fn::Sub": body}
}

func substituteVPC(v any) any {
	vpc := map[string]any{"Fn::GetAtt": []any{"VPC", "Outputs.VPC"}}
	switch node := v.(type) {
	case string:
		if node == WorkloadBoundaryVPC {
			return vpc
		}
		if strings.Contains(node, WorkloadBoundaryVPC) {
			return substituteVPC(map[string]any{"Fn::Sub": node})
		}
		return node
	case []any:
		out := make([]any, len(node))
		for i, item := range node {
			out[i] = substituteVPC(item)
		}
		return out
	case map[string]any:
		if body, ok := node["Fn::Sub"].(string); ok && len(node) == 1 {
			if !strings.Contains(body, WorkloadBoundaryVPC) {
				return node
			}
			return map[string]any{"Fn::Sub": []any{strings.ReplaceAll(body, WorkloadBoundaryVPC, "${InstallVpcId}"), map[string]any{"InstallVpcId": vpc}}}
		}
		out := make(map[string]any, len(node))
		for k, item := range node {
			out[k] = substituteVPC(item)
		}
		return out
	}
	return v
}

func copyStatement(stmt map[string]any) map[string]any {
	out := make(map[string]any, len(stmt))
	for k, v := range stmt {
		out[k] = v
	}
	return out
}

func iamRolePattern(pattern string) map[string]any {
	return map[string]any{"Fn::Sub": "arn:${AWS::Partition}:iam::*:role/" + pattern}
}

func controlPlaneRoleARNs() []any {
	return []any{
		iamRolePattern("*-runner-instance"),
		iamRolePattern("*-phone-home"),
		iamRolePattern("*-subnet-validator-role"),
		iamRolePattern("nuon-setup-guard-*"),
		iamRolePattern("nuon-deprovision-*"),
	}
}

func denyControlPlaneLambdas() map[string]any {
	fn := func(name string) map[string]any {
		return map[string]any{"Fn::Sub": "arn:${AWS::Partition}:lambda:*:*:function:" + name}
	}
	return map[string]any{
		"Sid":      "DenyControlPlaneLambdas",
		"Effect":   "Deny",
		"Action":   protectedLambdaActions,
		"Resource": []any{fn("nuon-setup-guard-*"), fn("nuon-deprovision-*"), fn("*-RunnerPhoneHome-*"), fn("*-subnet-validator*")},
	}
}

// finishDeclaredWorkloadBoundaries adds the denies every declared boundary carries, and the
// guard that replaces the boundary on the runner's own roles. A boundary derived from those
// roles' policies allows exactly what they already hold, so on them only its denies matter.
func finishDeclaredWorkloadBoundaries(resources map[string]any, boundaries []WorkloadBoundary, resourceTagDomain string) error {
	var boundaryRefs []any
	for _, b := range boundaries {
		boundaryRefs = append(boundaryRefs, map[string]any{"Ref": workloadBoundaryLogicalID(b.Name)})
	}
	if err := boundPolicyAttachGrantsTo(resources, nil, boundaryRefs); err != nil {
		return err
	}
	// The guard names every policy the roles attach, so overflow has to move first.
	if err := moveInlinePolicyOverflow(resources); err != nil {
		return err
	}

	roles := runnerRoles(resources, RunnerAssumableTagKey(resourceTagDomain))
	if _, exists := resources[runnerGuardID]; exists {
		return fmt.Errorf("template already defines %s", runnerGuardID)
	}

	var roleARNs, policyARNs []any
	attached := map[string]bool{}
	for _, id := range sortedKeys(roles) {
		props, _ := resources[id].(map[string]any)["Properties"].(map[string]any)
		arn, err := roleNameARN(props["RoleName"])
		if err != nil {
			return fmt.Errorf("role %s: %w", id, err)
		}
		roleARNs = append(roleARNs, arn)
		for _, ref := range collectRefs(props["ManagedPolicyArns"]) {
			if rsrc, ok := resources[ref].(map[string]any); ok && rsrc["Type"] == "AWS::IAM::ManagedPolicy" {
				attached[ref] = true
			}
		}
	}
	for _, id := range sortedKeys(attached) {
		policyARNs = append(policyARNs, map[string]any{"Ref": id})
	}

	var boundaryARNs []any
	refs := map[string]any{}
	for _, b := range boundaries {
		boundaryARNs = append(boundaryARNs, workloadBoundaryNamedARN(b.Name))
		refs[b.Name] = map[string]any{"Ref": workloadBoundaryLogicalID(b.Name)}
	}

	for _, b := range boundaries {
		rsrc := resources[workloadBoundaryLogicalID(b.Name)].(map[string]any)
		doc := rsrc["Properties"].(map[string]any)["PolicyDocument"].(map[string]any)
		services := map[string]bool{}
		for _, s := range allowStatements(doc) {
			for _, a := range extractStringList(s.(map[string]any)["Action"]) {
				svc, _, _ := splitIAMAction(a)
				services[strings.ToLower(svc)] = true
			}
		}
		statements := doc["Statement"].([]any)
		// checkWorkloadBoundary refuses every other way to act on a role or policy.
		if services["iam"] {
			statements = append(statements, map[string]any{
				"Sid": "DenyPassingRunnerRoles", "Effect": "Deny", "Action": "iam:PassRole",
				"Resource": append(controlPlaneRoleARNs(), roleARNs...),
			})
		}
		if services["lambda"] {
			statements = append(statements, denyControlPlaneLambdas())
		}
		if services["secretsmanager"] {
			statements = append(statements, map[string]any{
				"Sid": "DenyDeploymentSecret", "Effect": "Deny", "Action": "secretsmanager:*",
				"Resource": map[string]any{"Ref": MarketplaceSecretParam},
			})
		}
		doc["Statement"] = statements
		n, err := renderedPolicyDocumentLength(rsrc)
		if err != nil {
			return err
		}
		if n > maxManagedPolicyChars {
			return fmt.Errorf("workload boundary %q is %d characters with Nuon's denies, over the %d character IAM limit: split it into boundaries for fewer roles", b.Name, n, maxManagedPolicyChars)
		}
	}

	protected := append(controlPlaneRoleARNs(), boundaryARNs...)
	protected = append(protected, roleARNs...)
	protected = append(protected, policyARNs...)
	guard := []any{
		// StringNotEquals also matches when the request names no boundary at all.
		map[string]any{
			"Sid": "DenyRoleWithoutBoundary", "Effect": "Deny", "Action": boundaryRoleActions, "Resource": "*",
			"Condition": map[string]any{"StringNotEquals": map[string]any{"iam:PermissionsBoundary": boundaryARNs}},
		},
		map[string]any{
			"Sid": "DenyBoundaryRemoval", "Effect": "Deny", "Resource": "*",
			"Action": []string{"iam:DeleteRolePermissionsBoundary", "iam:DeleteUserPermissionsBoundary"},
		},
		map[string]any{
			"Sid": "DenyRunnerAndBoundaryChanges", "Effect": "Deny", "Action": protectedIAMActions, "Resource": protected,
		},
		denyControlPlaneLambdas(),
		map[string]any{
			"Sid": "DenyInstallStackChanges", "Effect": "Deny", "Action": protectedStackActions,
			"Resource": map[string]any{"Ref": "AWS::StackId"},
		},
	}
	policy := map[string]any{
		"Type": "AWS::IAM::ManagedPolicy",
		"Properties": map[string]any{
			"Description":       "Stops the runner's roles from changing themselves, their policies, the workload boundaries or this stack.",
			"ManagedPolicyName": map[string]any{"Fn::Sub": "${AWS::StackName}-runner-guard"},
			"PolicyDocument":    map[string]any{"Version": "2012-10-17", "Statement": guard},
		},
	}
	n, err := renderedPolicyDocumentLength(policy)
	if err != nil {
		return err
	}
	if n > maxManagedPolicyChars {
		return fmt.Errorf("the runner guard is %d characters, over the %d character IAM limit: the app declares too many roles and policies", n, maxManagedPolicyChars)
	}
	resources[runnerGuardID] = policy

	for _, id := range sortedKeys(roles) {
		props := resources[id].(map[string]any)["Properties"].(map[string]any)
		arns, err := policyARNList(props["ManagedPolicyArns"])
		if err != nil {
			return fmt.Errorf("role %s: %w", id, err)
		}
		arns = append(arns, map[string]any{"Ref": runnerGuardID})
		if len(arns) > maxManagedPoliciesPerRole {
			return fmt.Errorf("role %s attaches %d managed policies with the runner guard, over the IAM limit of %d", id, len(arns), maxManagedPoliciesPerRole)
		}
		props["ManagedPolicyArns"] = arns
	}

	if php, ok := resources["PhoneHomeProps"].(map[string]any); ok {
		if props, ok := php["Properties"].(map[string]any); ok {
			props["workload_boundary_arns"] = refs
		}
	}
	return nil
}

func policyARNList(v any) ([]any, error) {
	if v == nil {
		return nil, nil
	}
	list, ok := v.([]any)
	if !ok {
		return nil, fmt.Errorf("ManagedPolicyArns is not a list, so the runner guard cannot be attached")
	}
	return append([]any{}, list...), nil
}

func roleNameARN(name any) (any, error) {
	const prefix = "arn:${AWS::Partition}:iam::*:role/"
	switch n := name.(type) {
	case string:
		return map[string]any{"Fn::Sub": prefix + escapeSub(n)}, nil
	case map[string]any:
		switch sub := n["Fn::Sub"].(type) {
		case string:
			return map[string]any{"Fn::Sub": prefix + sub}, nil
		case []any:
			if body, ok := sub[0].(string); ok && len(sub) == 2 {
				return map[string]any{"Fn::Sub": []any{prefix + body, sub[1]}}, nil
			}
		}
	}
	return nil, fmt.Errorf("has no literal name for the runner guard to protect")
}

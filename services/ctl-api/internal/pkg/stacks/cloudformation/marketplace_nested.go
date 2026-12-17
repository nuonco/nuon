package cloudformation

import (
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

var customNestedAllowedIAMTypes = map[string]bool{
	"AWS::IAM::InstanceProfile":   true,
	"AWS::IAM::ServiceLinkedRole": true,
}

// nestedServiceRoles are the roles a custom nested stack may create: one AWS service assumes
// them, with only these AWS managed policies. Such a role needs no permissions boundary,
// because no principal in the account can assume it, and the runner's own policies only
// attach policies to roles that carry a workload boundary.
var nestedServiceRoles = map[string][]string{
	"network-connectors.lambda.amazonaws.com": {"AWSLambdaNetworkConnectorOperatorPolicy"},
}

var nestedServiceRoleProperties = map[string]bool{
	"RoleName": true, "Description": true, "AssumeRolePolicyDocument": true, "ManagedPolicyArns": true, "Tags": true,
}

var nestedForbiddenTypes = map[string]bool{
	"AWS::CloudFormation::Stack":    true,
	"AWS::CloudFormation::StackSet": true,
}

// ValidateMarketplaceCustomNestedTemplate rejects a vendor custom nested stack that
// declares IAM identities or policies other than nestedServiceRoles, further nested stacks,
// or transforms. identityParams are as in ValidateMarketplaceNuonNestedTemplate. Nested
// stacks run under the same Quick Launch role as the root, which may create and change
// roles named after the install or runner ID without a permissions boundary, and the
// workload boundary is only attached to roles in the root template.
func ValidateMarketplaceCustomNestedTemplate(name string, templateBytes []byte, identityParams []string) error {
	resources, err := marketplaceNestedResources(name, templateBytes)
	if err != nil {
		return err
	}
	params := map[string]bool{}
	for _, p := range identityParams {
		params[p] = true
	}
	for _, logicalID := range sortedKeys(resources) {
		typ := resources[logicalID].typ
		if typ == "AWS::IAM::Role" && isNestedServiceRole(resources[logicalID].body) {
			props, _ := resources[logicalID].body["Properties"].(map[string]any)
			if !nameStartsWithParam(props["RoleName"], params) {
				return fmt.Errorf("custom nested stack %q role %q is not named after the install ID, so the AWS Marketplace Quick Launch role cannot create it: set RoleName to !Sub ${NuonInstallID}-<name>", name, logicalID)
			}
			continue
		}
		if strings.HasPrefix(typ, "AWS::IAM::") && !customNestedAllowedIAMTypes[typ] {
			return fmt.Errorf("custom nested stack %q declares IAM resource %q (%s); AWS Marketplace installs cannot bound roles or policies in nested stacks, move it to the app's roles config", name, logicalID, typ)
		}
		if err := checkNestedResourceType(name, logicalID, typ); err != nil {
			return err
		}
	}
	return nil
}

func isNestedServiceRole(body map[string]any) bool {
	props, _ := body["Properties"].(map[string]any)
	for key := range props {
		if !nestedServiceRoleProperties[key] {
			return false
		}
	}
	trust, _ := props["AssumeRolePolicyDocument"].(map[string]any)
	statements, _ := trust["Statement"].([]any)
	if len(statements) != 1 {
		return false
	}
	stmt, _ := statements[0].(map[string]any)
	for key := range stmt {
		switch key {
		case "Sid", "Effect", "Principal", "Action", "Condition":
		default:
			return false
		}
	}
	principal, _ := stmt["Principal"].(map[string]any)
	services := extractAnyList(principal["Service"])
	actions := extractAnyList(stmt["Action"])
	if len(principal) != 1 || len(services) != 1 || len(actions) != 1 || actions[0] != "sts:AssumeRole" {
		return false
	}
	service, _ := services[0].(string)
	allowed, ok := nestedServiceRoles[service]
	if !ok {
		return false
	}
	policies, isList := props["ManagedPolicyArns"].([]any)
	if props["ManagedPolicyArns"] != nil && !isList {
		return false
	}
	for _, p := range policies {
		arn, _ := p.(string)
		if node, isMap := p.(map[string]any); isMap && len(node) == 1 {
			arn, _ = node["Fn::Sub"].(string)
		}
		policy, found := strings.CutPrefix(strings.Replace(arn, "${AWS::Partition}", "aws", 1), "arn:aws:iam::aws:policy/")
		if !found || !slices.Contains(allowed, policy) {
			return false
		}
	}
	return true
}

// NestedTemplateKind says which Nuon nested template is being validated.
type NestedTemplateKind string

const (
	NestedTemplateVPC    NestedTemplateKind = "vpc"
	NestedTemplateRunner NestedTemplateKind = "runner"
)

// protectedNestedRoleSuffixes are the role names DenyRunnerAndBoundaryChanges protects. A role
// in a Nuon nested template gets no workload permissions boundary, so it must be one the
// boundary denies changes to.
var protectedNestedRoleSuffixes = []string{"-runner-instance", "-subnet-validator-role"}

const minRunnerTemplateURL = "https://nuon-artifacts.s3.us-west-2.amazonaws.com/aws-cloudformation-templates/v0.7.1/runner/asg/stack.yaml"

// ValidateMarketplaceNuonNestedTemplate checks the VPC and runner nested templates, which
// may create roles, for roles the Quick Launch role cannot create. identityParams are the
// template parameters the root passes the bare install or runner ID to. Every role must be
// named after one of them: the Quick Launch role cannot reach a role CloudFormation names
// after the buyer's stack, because the buyer may rename the stack.
func ValidateMarketplaceNuonNestedTemplate(kind NestedTemplateKind, name string, templateBytes []byte, identityParams []string) error {
	resources, err := marketplaceNestedResources(name, templateBytes)
	if err != nil {
		return err
	}
	params := map[string]bool{}
	for _, p := range identityParams {
		params[p] = true
	}
	hint := "pass the install ID to the nested template as a parameter and set RoleName to !Sub ${<parameter>}-<name>"
	if len(identityParams) > 0 {
		options := make([]string, 0, len(identityParams))
		for _, p := range identityParams {
			options = append(options, "!Sub ${"+p+"}-<name>")
		}
		sort.Strings(options)
		hint = "set RoleName to " + strings.Join(options, " or ")
	}
	bodies := make(map[string]any, len(resources))
	for logicalID, rsrc := range resources {
		bodies[logicalID] = rsrc.body
	}
	if err := validateInlinePolicySizes(bodies, policyDocumentChars); err != nil {
		return fmt.Errorf("nested template %q: %w", name, err)
	}
	for _, logicalID := range sortedKeys(resources) {
		rsrc := resources[logicalID]
		if err := checkNestedResourceType(name, logicalID, rsrc.typ); err != nil {
			return err
		}
		if rsrc.typ != "AWS::IAM::Role" {
			continue
		}
		props, _ := rsrc.body["Properties"].(map[string]any)
		if path, ok := props["Path"]; ok && path != "/" {
			return fmt.Errorf("nested template %q role %q sets Path, which AWS Marketplace Quick Launch does not scope by: remove Path", name, logicalID)
		}
		roleName, ok := props["RoleName"]
		if !ok || isNoValue(roleName) {
			if kind == NestedTemplateRunner {
				return fmt.Errorf("runner nested template %q leaves role %q unnamed, so a buyer who renames the stack cannot launch it: use runner template v0.7.1 or later (runner_nested_template_url = %s)", name, logicalID, minRunnerTemplateURL)
			}
			return fmt.Errorf("%s nested template %q leaves role %q unnamed, so a buyer who renames the stack cannot launch it: %s", kind, name, logicalID, hint)
		}
		if !nameStartsWithParam(roleName, params) {
			return fmt.Errorf("nested template %q role %q is not named after the install or runner ID, so the AWS Marketplace Quick Launch role cannot create it: %s", name, logicalID, hint)
		}
		if !nameEndsWithSuffix(roleName, protectedNestedRoleSuffixes) {
			return fmt.Errorf("nested template %q role %q must be named with one of the suffixes %s: Nuon attaches no permissions boundary to roles in nested templates, so only roles the boundary denies changes to are allowed", name, logicalID, strings.Join(protectedNestedRoleSuffixes, ", "))
		}
	}
	return nil
}

func checkNestedResourceType(name, logicalID, typ string) error {
	switch {
	case nestedForbiddenTypes[typ], strings.HasPrefix(typ, "AWS::Serverless::"), strings.HasSuffix(typ, "::MODULE"):
		return fmt.Errorf("nested template %q declares %q (%s); AWS Marketplace installs only check one level of nested stacks, move its resources into the nested template", name, logicalID, typ)
	}
	return nil
}

func isNoValue(v any) bool {
	node, ok := v.(map[string]any)
	return ok && len(node) == 1 && node["Ref"] == "AWS::NoValue"
}

func nameStartsWithParam(v any, params map[string]bool) bool {
	node, ok := v.(map[string]any)
	if !ok || len(node) != 1 {
		return false
	}
	if ref, ok := node["Ref"].(string); ok {
		return params[ref]
	}
	if sub, ok := node["Fn::Sub"]; ok {
		body, ok := literalSub(sub)
		if !ok {
			return false
		}
		var vars map[string]any
		if list, isList := sub.([]any); isList {
			vars, _ = list[1].(map[string]any)
		}
		for p := range params {
			if _, shadowed := vars[p]; !shadowed && strings.HasPrefix(body, "${"+p+"}") {
				return true
			}
		}
		return false
	}
	join, _ := node["Fn::Join"].([]any)
	if len(join) != 2 {
		return false
	}
	parts, _ := join[1].([]any)
	if len(parts) == 0 {
		return false
	}
	first, _ := parts[0].(map[string]any)
	ref, _ := first["Ref"].(string)
	return len(first) == 1 && params[ref]
}

func nameEndsWithSuffix(v any, suffixes []string) bool {
	node, ok := v.(map[string]any)
	if !ok || len(node) != 1 {
		return false
	}
	var tail string
	if sub, ok := node["Fn::Sub"]; ok {
		body, ok := literalSub(sub)
		if !ok {
			return false
		}
		tail = body
	} else if join, ok := node["Fn::Join"].([]any); ok && len(join) == 2 {
		parts, _ := join[1].([]any)
		if len(parts) == 0 {
			return false
		}
		tail, _ = parts[len(parts)-1].(string)
	} else {
		return false
	}
	for _, suffix := range suffixes {
		if strings.HasSuffix(tail, suffix) {
			return true
		}
	}
	return false
}

type nestedResource struct {
	typ  string
	body map[string]any
}

func marketplaceNestedResources(name string, templateBytes []byte) (map[string]nestedResource, error) {
	var root yaml.Node
	if err := yaml.Unmarshal(templateBytes, &root); err != nil {
		return nil, fmt.Errorf("parse nested template %q: %w", name, err)
	}
	c := &cfnYAMLConverter{}
	raw, err := c.convert(&root)
	if err != nil {
		return nil, fmt.Errorf("parse nested template %q: %w", name, err)
	}
	doc, ok := raw.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("parse nested template %q: not a CloudFormation template", name)
	}
	if _, ok := doc["Transform"]; ok {
		return nil, fmt.Errorf("nested template %q uses a transform, which can add resources AWS Marketplace packaging cannot check: expand it before publishing", name)
	}
	if containsTransform(doc) {
		return nil, fmt.Errorf("nested template %q uses Fn::Transform, which can add resources AWS Marketplace packaging cannot check: expand it before publishing", name)
	}
	rawResources, _ := doc["Resources"].(map[string]any)
	if rawResources == nil {
		return nil, fmt.Errorf("parse nested template %q: no Resources section", name)
	}
	if err := validateResourceCount(fmt.Sprintf("nested template %q", name), rawResources); err != nil {
		return nil, err
	}
	resources := make(map[string]nestedResource, len(rawResources))
	for logicalID, r := range rawResources {
		body, _ := r.(map[string]any)
		typ, _ := body["Type"].(string)
		if typ == "" {
			return nil, fmt.Errorf("parse nested template %q: resource %q has no literal Type", name, logicalID)
		}
		resources[logicalID] = nestedResource{typ: typ, body: body}
	}
	return resources, nil
}

func containsTransform(v any) bool {
	switch node := v.(type) {
	case map[string]any:
		for k, child := range node {
			if k == "Fn::Transform" || containsTransform(child) {
				return true
			}
		}
	case []any:
		for _, child := range node {
			if containsTransform(child) {
				return true
			}
		}
	}
	return false
}

const maxNestedTemplateNodes = 1 << 20

// cfnYAMLConverter turns a CloudFormation YAML or JSON document into the JSON shape,
// expanding short-form intrinsics, aliases and merge keys. Duplicate keys are rejected
// because a parser that keeps a different one than CloudFormation would check the wrong
// resource.
type cfnYAMLConverter struct {
	nodes int
}

func (c *cfnYAMLConverter) convert(n *yaml.Node) (any, error) {
	c.nodes++
	if c.nodes > maxNestedTemplateNodes {
		return nil, fmt.Errorf("template expands to more than %d nodes", maxNestedTemplateNodes)
	}
	switch n.Kind {
	case yaml.DocumentNode:
		if len(n.Content) == 0 {
			return nil, nil
		}
		return c.convert(n.Content[0])
	case yaml.AliasNode:
		return c.convert(n.Alias)
	}

	var value any
	switch n.Kind {
	case yaml.ScalarNode:
		if strings.HasPrefix(n.Tag, "!!") {
			if err := n.Decode(&value); err != nil {
				return nil, err
			}
		} else {
			value = n.Value
		}
	case yaml.SequenceNode:
		items := make([]any, 0, len(n.Content))
		for _, child := range n.Content {
			item, err := c.convert(child)
			if err != nil {
				return nil, err
			}
			items = append(items, item)
		}
		value = items
	case yaml.MappingNode:
		m, err := c.mapping(n)
		if err != nil {
			return nil, err
		}
		value = m
	default:
		return nil, fmt.Errorf("unsupported YAML node at line %d", n.Line)
	}

	if strings.HasPrefix(n.Tag, "!!") || n.Tag == "" {
		return value, nil
	}
	fn := strings.TrimPrefix(n.Tag, "!")
	switch fn {
	case "Ref", "Condition":
		return map[string]any{fn: value}, nil
	case "GetAtt":
		if s, ok := value.(string); ok {
			resource, attr, _ := strings.Cut(s, ".")
			return map[string]any{"Fn::GetAtt": []any{resource, attr}}, nil
		}
	}
	return map[string]any{"Fn::" + fn: value}, nil
}

func (c *cfnYAMLConverter) mapping(n *yaml.Node) (map[string]any, error) {
	out := map[string]any{}
	var merges []*yaml.Node
	for i := 0; i+1 < len(n.Content); i += 2 {
		keyNode, valNode := n.Content[i], n.Content[i+1]
		if keyNode.Kind == yaml.AliasNode {
			keyNode = keyNode.Alias
		}
		if keyNode.Kind != yaml.ScalarNode {
			return nil, fmt.Errorf("non-scalar mapping key at line %d", keyNode.Line)
		}
		if keyNode.Tag == "!!merge" {
			merges = append(merges, valNode)
			continue
		}
		if _, dup := out[keyNode.Value]; dup {
			return nil, fmt.Errorf("duplicate key %q at line %d", keyNode.Value, keyNode.Line)
		}
		v, err := c.convert(valNode)
		if err != nil {
			return nil, err
		}
		out[keyNode.Value] = v
	}
	for _, m := range merges {
		merged, err := c.convert(m)
		if err != nil {
			return nil, err
		}
		sources, ok := merged.([]any)
		if !ok {
			sources = []any{merged}
		}
		for _, src := range sources {
			sm, ok := src.(map[string]any)
			if !ok {
				return nil, fmt.Errorf("merge key at line %d does not reference a mapping", m.Line)
			}
			for k, v := range sm {
				if _, set := out[k]; !set {
					out[k] = v
				}
			}
		}
	}
	return out, nil
}

// NestedStackIdentityParameters returns, per nested stack, the parameters the compiled
// marketplace root passes the bare install or runner ID to.
func NestedStackIdentityParameters(rootTemplateJSON []byte) (map[string][]string, error) {
	var doc map[string]any
	if err := json.Unmarshal(rootTemplateJSON, &doc); err != nil {
		return nil, err
	}
	targets := map[string]bool{}
	for _, key := range []string{installIDSecretKey, runnerIDSecretKey} {
		targets[canonicalJSONKey(identitySecretRef(key))] = true
	}
	resources, _ := doc["Resources"].(map[string]any)
	out := map[string][]string{}
	for logicalID, raw := range resources {
		rsrc, _ := raw.(map[string]any)
		if rsrc["Type"] != "AWS::CloudFormation::Stack" {
			continue
		}
		props, _ := rsrc["Properties"].(map[string]any)
		params, _ := props["Parameters"].(map[string]any)
		for name, val := range params {
			node, _ := val.(map[string]any)
			sub, _ := node["Fn::Sub"].([]any)
			if len(sub) != 2 {
				continue
			}
			body, _ := sub[0].(string)
			vars, _ := sub[1].(map[string]any)
			if !strings.HasPrefix(body, "${") || !strings.HasSuffix(body, "}") {
				continue
			}
			if target, ok := vars[body[2:len(body)-1]]; ok && targets[canonicalJSONKey(target)] {
				out[logicalID] = append(out[logicalID], name)
			}
		}
		sort.Strings(out[logicalID])
	}
	return out, nil
}

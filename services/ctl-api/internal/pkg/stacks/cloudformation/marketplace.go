package cloudformation

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/nuonco/nuon/pkg/appbundle"
)

// MarketplaceSecretParam is the only per-buyer parameter of a marketplace template. AWS
// Marketplace Quick Launch writes the buyer's deployment parameters into a Secrets Manager
// secret in the buyer account and passes its ARN in by parameter name.
const MarketplaceSecretParam = "NuonInstallSecretArn"

const phoneHomeURLEnvVar = "NUON_PHONE_HOME_URL"

// MarketplaceIdentity maps a sentinel rendered into the template to the key of the buyer
// secret that carries the real value.
type MarketplaceIdentity struct {
	Sentinel  string
	SecretKey string
}

// MarketplacePackage places the nested templates beside the root template. Marketplace
// copies nested templates from the defaults of the MPS3 parameters when the package is
// published, and buyers launch that copy, so a stale default ships a stale template.
type MarketplacePackage struct {
	S3BucketName      string
	S3BucketRegion    string
	S3KeyPrefix       string
	AgreementCheckURL string
	// NestedKeys maps the source URL of each nested template to its key under S3KeyPrefix.
	NestedKeys map[string]string
}

func (p *MarketplacePackage) validate() error {
	if p.S3BucketName == "" || p.S3BucketRegion == "" {
		return fmt.Errorf("marketplace package needs an S3 bucket name and region")
	}
	if p.S3KeyPrefix != "" && !strings.HasSuffix(p.S3KeyPrefix, "/") {
		return fmt.Errorf("marketplace package S3 key prefix must end with /")
	}
	return nil
}

func (p *MarketplacePackage) parameters() map[string]any {
	return map[string]any{
		"MPS3BucketName": map[string]any{
			"Type":           "String",
			"Default":        p.S3BucketName,
			"AllowedPattern": `^[0-9a-z][0-9a-z.-]*[0-9a-z]$`,
			"Description":    "S3 bucket that holds the nested templates. Set by AWS Marketplace.",
		},
		"MPS3BucketRegion": map[string]any{
			"Type":        "String",
			"Default":     p.S3BucketRegion,
			"Description": "Region of the bucket that holds the nested templates. Set by AWS Marketplace.",
		},
		"MPS3KeyPrefix": map[string]any{
			"Type":           "String",
			"Default":        p.S3KeyPrefix,
			"AllowedPattern": `^([0-9a-zA-Z!_.*'()-]+/)*$`,
			"Description":    "Key prefix of the nested templates, ending with /. Set by AWS Marketplace.",
		},
	}
}

func (p *MarketplacePackage) templateURL(logicalID string, current any) (any, error) {
	source, ok := literalTemplateURL(current)
	if !ok {
		return nil, fmt.Errorf("nested stack %q has a template URL that is not a literal", logicalID)
	}
	key, ok := p.NestedKeys[source]
	if !ok {
		return nil, fmt.Errorf("nested stack %q loads %s, which is not in the marketplace package", logicalID, source)
	}
	return map[string]any{
		"Fn::Sub": "https://${MPS3BucketName}.s3.${MPS3BucketRegion}.${AWS::URLSuffix}/${MPS3KeyPrefix}" + key,
	}, nil
}

func literalTemplateURL(v any) (string, bool) {
	switch u := v.(type) {
	case string:
		return u, true
	case map[string]any:
		join, _ := u["Fn::Join"].([]any)
		if len(u) != 1 || len(join) != 2 {
			return "", false
		}
		sep, _ := join[0].(string)
		parts, _ := join[1].([]any)
		strs := make([]string, 0, len(parts))
		for _, part := range parts {
			s, ok := part.(string)
			if !ok {
				return "", false
			}
			strs = append(strs, s)
		}
		return strings.Join(strs, sep), true
	}
	return "", false
}

// ToMarketplaceTemplate turns a template rendered against sentinel identities into one
// static template for every buyer. Each sentinel becomes a secretsmanager dynamic reference
// against MarketplaceSecretParam.
//
// CloudFormation resolves those references in resource properties but not in custom resource
// properties or in the tags of a nested stack resource, so install-scoped nested stack tags are
// dropped (the nested stacks receive the install ID as a parameter and tag their own resources)
// and the phone-home URL is handed to the phone-home Lambda as an environment variable.
//
// With a package, every nested stack loads its template through the MPS3 parameters.
func ToMarketplaceTemplate(contents []byte, identities []MarketplaceIdentity, pkg *MarketplacePackage) ([]byte, error) {
	var doc map[string]any
	if err := json.Unmarshal(contents, &doc); err != nil {
		return nil, fmt.Errorf("decode template: %w", err)
	}
	if pkg != nil {
		if err := pkg.validate(); err != nil {
			return nil, err
		}
	}

	m := marketplaceRewriter{identities: identities, pkg: pkg}

	params, _ := doc["Parameters"].(map[string]any)
	if params == nil {
		params = map[string]any{}
		doc["Parameters"] = params
	}
	params[MarketplaceSecretParam] = map[string]any{
		"Type":           "String",
		"Description":    "ARN of the Secrets Manager secret that holds this install's deployment parameters, including the region it was registered for.",
		"AllowedPattern": `^arn:aws[a-z-]*:secretsmanager:[a-z0-9-]+:[0-9]{12}:secret:.+$`,
	}
	if pkg != nil {
		for name, param := range pkg.parameters() {
			if _, exists := params[name]; exists {
				return nil, fmt.Errorf("template already defines parameter %s", name)
			}
			params[name] = param
		}
	}

	// Quick Launch publishes one template for every region, and the setup guard
	// pins the stack region to the one the install was registered for.
	for _, section := range []string{"Resources", "Outputs"} {
		if v, ok := doc[section]; ok {
			doc[section] = substituteStackRegion(v)
		}
	}

	resources, _ := doc["Resources"].(map[string]any)
	stripSupersededRoleBoundaries(doc, resources)
	for _, logicalID := range sortedKeys(resources) {
		if m.contains(logicalID) {
			return nil, fmt.Errorf("resource logical ID %q contains an install identity", logicalID)
		}
		rsrc, ok := resources[logicalID].(map[string]any)
		if !ok {
			continue
		}
		if err := m.rewriteResource(resources, logicalID, rsrc); err != nil {
			return nil, err
		}
	}

	if err := addSetupGuard(resources, pkg); err != nil {
		return nil, err
	}
	if err := addDeprovision(resources); err != nil {
		return nil, err
	}
	if err := addWorkloadBoundary(resources); err != nil {
		return nil, err
	}
	if err := boundPolicyAttachGrants(resources); err != nil {
		return nil, err
	}
	gateOnSetupGuard(resources)
	deprovisionFirst(resources)

	for _, section := range []string{"Outputs", "Metadata", "Conditions", "Rules", "Mappings"} {
		if m.containsAny(doc[section]) {
			return nil, fmt.Errorf("template %s reference an install identity, which CloudFormation cannot resolve from a secret there", section)
		}
	}
	for name, param := range params {
		if name != MarketplaceSecretParam && m.containsAny(param) {
			return nil, fmt.Errorf("parameter %q references an install identity", name)
		}
	}

	encoded, err := json.Marshal(doc)
	if err != nil {
		return nil, err
	}
	for _, id := range m.identities {
		if len(id.Sentinel) >= 12 {
			prefix := id.Sentinel[:12]
			if strings.Contains(string(encoded), prefix) {
				return nil, fmt.Errorf("template contains truncated sentinel prefix %q; do not slice install/runner identities in stack templates", prefix)
			}
		}
	}
	return encoded, nil
}

type marketplaceRewriter struct {
	identities []MarketplaceIdentity
	pkg        *MarketplacePackage
}

func (m marketplaceRewriter) contains(s string) bool {
	for _, id := range m.identities {
		if strings.Contains(s, id.Sentinel) {
			return true
		}
	}
	return false
}

func (m marketplaceRewriter) containsAny(v any) bool {
	switch node := v.(type) {
	case string:
		return m.contains(node)
	case map[string]any:
		for k, child := range node {
			if m.contains(k) || m.containsAny(child) {
				return true
			}
		}
	case []any:
		for _, child := range node {
			if m.containsAny(child) {
				return true
			}
		}
	}
	return false
}

func (m marketplaceRewriter) rewriteResource(resources map[string]any, logicalID string, rsrc map[string]any) error {
	props, _ := rsrc["Properties"].(map[string]any)
	if props == nil {
		return nil
	}

	typ, _ := rsrc["Type"].(string)
	switch {
	case typ == "AWS::CloudFormation::Stack":
		if m.pkg != nil {
			url, err := m.pkg.templateURL(logicalID, props["TemplateURL"])
			if err != nil {
				return err
			}
			props["TemplateURL"] = url
		}
		if tags, ok := props["Tags"].([]any); ok {
			kept := make([]any, 0, len(tags))
			for _, tag := range tags {
				if !m.containsAny(tag) {
					kept = append(kept, tag)
				}
			}
			props["Tags"] = kept
		}
	case typ == "AWS::CloudFormation::CustomResource" || strings.HasPrefix(typ, "Custom::"):
		redirected, err := m.moveURLToFunctionEnv(resources, logicalID, props)
		if err != nil {
			return err
		}
		if redirected {
			rsrc["Properties"] = m.rewritePhoneHomeProps(props)
			return nil
		}
		if m.containsAny(props) {
			return fmt.Errorf("custom resource %q passes an install identity as a property, which CloudFormation does not resolve from a secret", logicalID)
		}
	}

	rsrc["Properties"] = m.rewrite(props)
	return nil
}

func MarketplacePhoneHomeToken(secretKey string) string {
	return "__NUON_MP_SECRET_" + secretKey + "__"
}

func (m marketplaceRewriter) replacePhoneHomeSentinels(s string) string {
	for _, id := range m.identities {
		if strings.Contains(s, id.Sentinel) {
			s = strings.ReplaceAll(s, id.Sentinel, MarketplacePhoneHomeToken(id.SecretKey))
		}
	}
	return s
}

func (m marketplaceRewriter) rewritePhoneHomeProps(v any) any {
	switch node := v.(type) {
	case string:
		return m.replacePhoneHomeSentinels(node)
	case map[string]any:
		out := make(map[string]any, len(node))
		for k, child := range node {
			out[m.replacePhoneHomeSentinels(k)] = m.rewritePhoneHomeProps(child)
		}
		return out
	case []any:
		for i, child := range node {
			node[i] = m.rewritePhoneHomeProps(child)
		}
		return node
	}
	return v
}

func (m marketplaceRewriter) moveURLToFunctionEnv(resources map[string]any, logicalID string, props map[string]any) (bool, error) {
	url, ok := props["url"].(string)
	if !ok || !m.contains(url) {
		return false, nil
	}

	fnID, err := serviceTokenFunction(props["ServiceToken"])
	if err != nil {
		return false, fmt.Errorf("custom resource %q: %w", logicalID, err)
	}
	fn, _ := resources[fnID].(map[string]any)
	fnProps, _ := fn["Properties"].(map[string]any)
	if fnProps == nil {
		return false, fmt.Errorf("custom resource %q: service token function %q not found", logicalID, fnID)
	}

	env, _ := fnProps["Environment"].(map[string]any)
	if env == nil {
		env = map[string]any{}
		fnProps["Environment"] = env
	}
	vars, _ := env["Variables"].(map[string]any)
	if vars == nil {
		vars = map[string]any{}
		env["Variables"] = vars
	}
	vars[phoneHomeURLEnvVar] = url
	props["url"] = ""

	// The stock script reads its bearer token from the JSON secret named by
	// NUON_PHONE_HOME_SECRET_ARN, under the key named by NUON_PHONE_HOME_ID.
	vars["NUON_PHONE_HOME_SECRET_ARN"] = map[string]any{"Ref": MarketplaceSecretParam}
	vars["NUON_PHONE_HOME_SECRET_REGION"] = secretRegion()
	vars["NUON_PHONE_HOME_ID"] = MarketplacePhoneHomeTokenSecretKey
	if err := grantSecretRead(resources, fnID, fnProps); err != nil {
		return false, err
	}
	return true, nil
}

// MarketplacePhoneHomeTokenSecretKey is the deployment parameter that holds the
// install's phone-home token.
const MarketplacePhoneHomeTokenSecretKey = "phone_home_token"

func secretRegion() map[string]any {
	return map[string]any{
		"Fn::Select": []any{3, map[string]any{"Fn::Split": []any{":", map[string]any{"Ref": MarketplaceSecretParam}}}},
	}
}

func grantSecretRead(resources map[string]any, fnID string, fnProps map[string]any) error {
	role, _ := resources[getAttResource(fnProps["Role"])].(map[string]any)
	roleProps, _ := role["Properties"].(map[string]any)
	if roleProps == nil {
		return fmt.Errorf("function %q: role must be Fn::GetAtt of a role in this template", fnID)
	}

	policies, _ := roleProps["Policies"].([]any)
	roleProps["Policies"] = append(policies, map[string]any{
		"PolicyName": "MarketplaceDeploymentParameters",
		"PolicyDocument": map[string]any{
			"Version": "2012-10-17",
			"Statement": []any{
				map[string]any{
					"Effect":   "Allow",
					"Action":   "secretsmanager:GetSecretValue",
					"Resource": map[string]any{"Ref": MarketplaceSecretParam},
				},
			},
		},
	})
	return nil
}

func serviceTokenFunction(token any) (string, error) {
	id := getAttResource(token)
	if id == "" {
		return "", fmt.Errorf("service token must be Fn::GetAtt of a Lambda function")
	}
	return id, nil
}

func getAttResource(v any) string {
	node, _ := v.(map[string]any)
	getAtt, _ := node["Fn::GetAtt"].([]any)
	if len(getAtt) != 2 {
		return ""
	}
	id, _ := getAtt[0].(string)
	return id
}

func (m marketplaceRewriter) rewrite(v any) any {
	switch node := v.(type) {
	case string:
		if !m.contains(node) {
			return node
		}
		body, vars := m.sub(escapeSub(node))
		return map[string]any{"Fn::Sub": []any{body, vars}}
	case map[string]any:
		if sub, ok := node["Fn::Sub"]; ok && len(node) == 1 {
			return map[string]any{"Fn::Sub": m.rewriteSub(sub)}
		}
		for k, child := range node {
			node[k] = m.rewrite(child)
		}
		return node
	case []any:
		for i, child := range node {
			node[i] = m.rewrite(child)
		}
		return node
	}
	return v
}

func (m marketplaceRewriter) rewriteSub(sub any) any {
	switch s := sub.(type) {
	case string:
		if !m.contains(s) {
			return s
		}
		body, vars := m.sub(s)
		return []any{body, vars}
	case []any:
		if len(s) != 2 {
			return s
		}
		body, _ := s[0].(string)
		existing, _ := s[1].(map[string]any)
		if existing == nil {
			existing = map[string]any{}
		}
		for k, child := range existing {
			existing[k] = m.rewrite(child)
		}
		if !m.contains(body) {
			return []any{body, existing}
		}
		body, vars := m.subWithExisting(body, existing)
		for k, val := range vars {
			existing[k] = val
		}
		return []any{body, existing}
	}
	return sub
}

func (m marketplaceRewriter) sub(body string) (string, map[string]any) {
	return m.subWithExisting(body, nil)
}

func (m marketplaceRewriter) subWithExisting(body string, existing map[string]any) (string, map[string]any) {
	vars := map[string]any{}
	for _, id := range m.identities {
		if !strings.Contains(body, id.Sentinel) {
			continue
		}
		target := map[string]any{
			"Fn::Sub": fmt.Sprintf("{{resolve:secretsmanager:${%s}:SecretString:%s}}", MarketplaceSecretParam, id.SecretKey),
		}
		base := subVarName(id.SecretKey)
		name := base
		for suffix := 2; ; suffix++ {
			var collision any
			var taken bool
			if existing != nil {
				collision, taken = existing[name]
			}
			if !taken {
				collision, taken = vars[name]
			}
			if !taken || canonicalJSONKey(collision) == canonicalJSONKey(target) {
				break
			}
			name = fmt.Sprintf("%s%d", base, suffix)
		}
		body = strings.ReplaceAll(body, id.Sentinel, "${"+name+"}")
		vars[name] = target
	}
	return body, vars
}

func substituteStackRegion(v any) any {
	const region = "${AWS::Region}"
	switch node := v.(type) {
	case string:
		if !strings.Contains(node, appbundle.StackRegionPlaceholder) {
			return node
		}
		return map[string]any{"Fn::Sub": strings.ReplaceAll(escapeSub(node), appbundle.StackRegionPlaceholder, region)}
	case map[string]any:
		if sub, ok := node["Fn::Sub"]; ok && len(node) == 1 {
			switch s := sub.(type) {
			case string:
				node["Fn::Sub"] = strings.ReplaceAll(s, appbundle.StackRegionPlaceholder, region)
			case []any:
				if len(s) == 2 {
					if body, ok := s[0].(string); ok {
						s[0] = strings.ReplaceAll(body, appbundle.StackRegionPlaceholder, region)
					}
					if vars, ok := s[1].(map[string]any); ok {
						for k, child := range vars {
							vars[k] = substituteStackRegion(child)
						}
					}
				}
			}
			return node
		}
		for k, child := range node {
			node[k] = substituteStackRegion(child)
		}
		return node
	case []any:
		for i, child := range node {
			node[i] = substituteStackRegion(child)
		}
		return node
	}
	return v
}

func escapeSub(s string) string {
	return strings.ReplaceAll(s, "${", "${!")
}

func subVarName(secretKey string) string {
	parts := nonAlnumSplitPattern.Split(secretKey, -1)
	var b strings.Builder
	b.WriteString("Marketplace")
	for _, p := range parts {
		if p != "" {
			b.WriteString(strings.ToUpper(p[:1]))
			b.WriteString(p[1:])
		}
	}
	return b.String()
}

// addWorkloadBoundary is the ceiling on every role this stack creates. It allows the
// role's own policies through, and refuses two things: a role created without this
// boundary, and any change to the runner role or to the boundary itself. The runner
// role lives in the nested stack and is matched by its name suffix.
const workloadBoundaryID = "WorkloadPermissionBoundary"

func addWorkloadBoundary(resources map[string]any) error {
	const logicalID = workloadBoundaryID
	if _, exists := resources[logicalID]; exists {
		return fmt.Errorf("template already defines %s", logicalID)
	}
	stripSupersededRoleBoundaries(nil, resources)

	allowed, err := boundaryAllowStatements(resources)
	if err != nil {
		return err
	}

	boundaryARN := workloadBoundaryARN()
	allowed, err = foldBoundaryAttachGrants(allowed, boundaryARN)
	if err != nil {
		return err
	}
	boundary := map[string]any{
		"Type": "AWS::IAM::ManagedPolicy",
		"Properties": map[string]any{
			"Description":       "Ceiling for roles this install creates. Terraform roles must set this as their permissions boundary.",
			"ManagedPolicyName": map[string]any{"Fn::Sub": "${AWS::StackName}-workload-boundary"},
			"PolicyDocument": map[string]any{
				"Version": "2012-10-17",
				"Statement": append(allowed,
					map[string]any{
						"Sid":      "DenyRoleWithoutBoundary",
						"Effect":   "Deny",
						"Action":   []string{"iam:CreateRole", "iam:PutRolePermissionsBoundary"},
						"Resource": "*",
						"Condition": map[string]any{
							"StringNotEquals": map[string]any{"iam:PermissionsBoundary": boundaryARN},
						},
					},
					// Role actions never match the policy ARN and policy actions never match
					// the role ARNs, so one statement denies exactly what two would.
					map[string]any{
						"Sid":    "DenyRunnerAndBoundaryChanges",
						"Effect": "Deny",
						"Action": []string{
							"iam:AttachRolePolicy", "iam:CreatePolicyVersion", "iam:DeletePolicy*",
							"iam:DeleteRole*", "iam:DetachRolePolicy", "iam:PutRole*",
							"iam:SetDefaultPolicyVersion", "iam:TagRole", "iam:UntagRole", "iam:Update*",
						},
						"Resource": []any{
							map[string]any{"Fn::Sub": "arn:${AWS::Partition}:iam::${AWS::AccountId}:role/*-runner-instance"},
							map[string]any{"Fn::Sub": "arn:${AWS::Partition}:iam::${AWS::AccountId}:role/*-phone-home"},
							boundaryARN,
						},
					},
				),
			},
		},
	}

	policyLen, err := policyDocumentLength(boundary)
	if err != nil {
		return err
	}
	if policyLen > maxManagedPolicyChars {
		return fmt.Errorf("workload boundary is %d characters, over the %d character IAM limit", policyLen, maxManagedPolicyChars)
	}
	resources[logicalID] = boundary
	if php, ok := resources["PhoneHomeProps"].(map[string]any); ok {
		if phpProps, ok := php["Properties"].(map[string]any); ok {
			phpProps["workload_boundary_arn"] = map[string]any{"Ref": logicalID}
		}
	}

	for _, logicalID := range sortedKeys(resources) {
		rsrc, ok := resources[logicalID].(map[string]any)
		if !ok || rsrc["Type"] != "AWS::IAM::Role" {
			continue
		}
		props, _ := rsrc["Properties"].(map[string]any)
		if props == nil {
			props = map[string]any{}
			rsrc["Properties"] = props
		}
		props["PermissionsBoundary"] = map[string]any{"Ref": "WorkloadPermissionBoundary"}
	}
	return nil
}

var boundableManagedPolicies = map[string][]any{
	"arn:aws:iam::aws:policy/service-role/AWSLambdaBasicExecutionRole": {
		map[string]any{
			"Effect":   "Allow",
			"Action":   []any{"logs:CreateLogGroup", "logs:CreateLogStream", "logs:PutLogEvents"},
			"Resource": "arn:aws:logs:*:*:*",
		},
	},
}

const maxManagedPolicyChars = 6144

func policyDocumentLength(policy map[string]any) (int, error) {
	return renderedPolicyDocumentLength(policy)
}

// boundaryAllowStatements is the union of what the roles in this template are
// allowed to do. The boundary caps every role at that union, so a role Terraform
// creates can never exceed what the install roles already hold. AWS managed policies
// cannot be read from the template, so a role that attaches one other than a known
// service-role policy is rejected: a boundary cannot be derived from it.
func boundaryAllowStatements(resources map[string]any) ([]any, error) {
	roleIDs := map[string]bool{}
	for id, raw := range resources {
		if rsrc, ok := raw.(map[string]any); ok && rsrc["Type"] == "AWS::IAM::Role" {
			roleIDs[id] = true
		}
	}

	var statements []any
	attached := map[string]bool{}
	for _, id := range sortedKeys(resources) {
		rsrc, ok := resources[id].(map[string]any)
		if !ok || rsrc["Type"] != "AWS::IAM::Role" {
			continue
		}
		props, _ := rsrc["Properties"].(map[string]any)

		inline, _ := props["Policies"].([]any)
		for _, p := range inline {
			if policy, ok := p.(map[string]any); ok {
				statements = append(statements, allowStatements(policy["PolicyDocument"])...)
			}
		}

		if err := collectManagedPolicy(id, props["ManagedPolicyArns"], attached, &statements); err != nil {
			return nil, err
		}
	}

	for _, id := range sortedKeys(resources) {
		rsrc, ok := resources[id].(map[string]any)
		if !ok {
			continue
		}
		props, _ := rsrc["Properties"].(map[string]any)
		switch rsrc["Type"] {
		case "AWS::IAM::ManagedPolicy":
			if attached[id] {
				statements = append(statements, allowStatements(props["PolicyDocument"])...)
			}
		case "AWS::IAM::Policy":
			if policyTargetsRole(props["Roles"], roleIDs) {
				statements = append(statements, allowStatements(props["PolicyDocument"])...)
			}
		}
	}
	return compactBoundaryStatements(dedupeStatements(statements)), nil
}

func collectManagedPolicy(roleID string, v any, attached map[string]bool, statements *[]any) error {
	switch node := v.(type) {
	case string:
		known, ok := boundableManagedPolicies[node]
		if !ok {
			return fmt.Errorf("role %s attaches %s, which cannot be bounded in a Marketplace template: use inline or named policies", roleID, node)
		}
		*statements = append(*statements, known...)
	case []any:
		for _, item := range node {
			if err := collectManagedPolicy(roleID, item, attached, statements); err != nil {
				return err
			}
		}
	case map[string]any:
		if ref, ok := node["Ref"].(string); ok {
			if ref != "AWS::NoValue" {
				attached[ref] = true
			}
			return nil
		}
		if branch, ok := node["Fn::If"].([]any); ok && len(branch) == 3 {
			if err := collectManagedPolicy(roleID, branch[1], attached, statements); err != nil {
				return err
			}
			return collectManagedPolicy(roleID, branch[2], attached, statements)
		}
	}
	return nil
}

func policyTargetsRole(v any, roleIDs map[string]bool) bool {
	switch node := v.(type) {
	case []any:
		for _, item := range node {
			if policyTargetsRole(item, roleIDs) {
				return true
			}
		}
	case map[string]any:
		if ref, ok := node["Ref"].(string); ok {
			return roleIDs[ref]
		}
		if branch, ok := node["Fn::If"].([]any); ok && len(branch) == 3 {
			return policyTargetsRole(branch[1], roleIDs) || policyTargetsRole(branch[2], roleIDs)
		}
	}
	return false
}

// A managed policy is capped at 6,144 characters, and several roles usually share statements.
func dedupeStatements(statements []any) []any {
	seen := map[string]bool{}
	out := make([]any, 0, len(statements))
	for _, stmt := range statements {
		key, err := json.Marshal(stmt)
		if err != nil || seen[string(key)] {
			continue
		}
		seen[string(key)] = true
		out = append(out, stmt)
	}
	return out
}

func allowStatements(document any) []any {
	doc, _ := document.(map[string]any)
	var raw []any
	switch s := doc["Statement"].(type) {
	case []any:
		raw = s
	case map[string]any:
		raw = []any{s}
	}

	var out []any
	for _, item := range raw {
		if stmt, ok := item.(map[string]any); ok && stmt["Effect"] == "Allow" {
			out = append(out, stmt)
		}
	}
	return out
}

// MarketplaceRegionSecretKey is the deployment parameter that holds the region the
// install was registered for. The stack refuses to create anywhere else.
const MarketplaceRegionSecretKey = "region"

const (
	setupGuardID         = "SetupGuard"
	setupGuardFunctionID = "SetupGuardFunction"
	setupGuardRoleID     = "SetupGuardRole"
)

const setupGuardCode = `import datetime
import json
import os
import urllib.request

import boto3
import cfnresponse

NOT_FINISHED = (
    "Setup is not finished. Go back to the AWS Marketplace page, choose Step 2 "
    "'Sign in or create an account', complete the setup, refresh the page, then launch this template again."
)
EXPIRED = (
    "Your setup expired on %s. Go back to the AWS Marketplace page, repeat Step 2 "
    "'Sign in or create an account', refresh the page, then launch this template again."
)
REGION_MISMATCH = "This install is registered for %s. Launch the stack in %s, not %s."
ENDED = (
    "This subscription is no longer active. Subscribe again in AWS Marketplace, complete Step 2 "
    "'Sign in or create an account', refresh the page, then launch this template again."
)
UNVERIFIED = (
    "We could not confirm your subscription. Try launching again in a few minutes. If it keeps "
    "failing, contact support with your AWS account ID."
)


def handler(event, context):
    req_type = event.get("RequestType")
    if req_type == "Delete":
        cfnresponse.send(event, context, cfnresponse.SUCCESS, {}, "setup-guard")
        return
    arn = os.environ["NUON_SECRET_ARN"]
    sm = boto3.client("secretsmanager", region_name=os.environ["NUON_SECRET_REGION"])
    try:
        meta = sm.describe_secret(SecretId=arn)
        values = json.loads(sm.get_secret_value(SecretId=arn)["SecretString"])
    except Exception:
        cfnresponse.send(event, context, cfnresponse.FAILED, {}, "setup-guard", reason=NOT_FINISHED)
        return
    install_id = values.get("install_id", "")
    if not install_id:
        cfnresponse.send(event, context, cfnresponse.FAILED, {}, "setup-guard", reason=NOT_FINISHED)
        return
    expected_region = values.get("region", "")
    actual_region = os.environ.get("AWS_REGION", "")
    if expected_region and expected_region != actual_region:
        reason = REGION_MISMATCH % (expected_region, expected_region, actual_region)
        cfnresponse.send(event, context, cfnresponse.FAILED, {}, "setup-guard", reason=reason)
        return
    if req_type == "Create":
        tags = {x["Key"]: x["Value"] for x in meta.get("Tags", [])}
        raw = tags.get("expirationDate")
        if raw:
            expires = datetime.datetime.fromisoformat(raw.replace("Z", "+00:00"))
            if expires < datetime.datetime.now(datetime.timezone.utc):
                cfnresponse.send(event, context, cfnresponse.FAILED, {}, "setup-guard", reason=EXPIRED % expires.strftime("%Y-%m-%d %H:%M UTC"))
                return
        check_url = os.environ.get("NUON_AGREEMENT_CHECK_URL", "")
        if check_url:
            headers = {"Content-Type": "application/json"}
            if values.get("phone_home_token"):
                headers["Authorization"] = "Bearer " + values["phone_home_token"]
            body = json.dumps({"install_id": install_id, "agreement_id": values.get("agreement_id", "")}).encode("utf-8")
            req = urllib.request.Request(check_url, data=body, method="POST", headers=headers)
            try:
                with urllib.request.urlopen(req, timeout=15) as resp:
                    result = json.loads(resp.read())
            except Exception:
                cfnresponse.send(event, context, cfnresponse.FAILED, {}, "setup-guard", reason=UNVERIFIED)
                return
            if not result.get("active"):
                cfnresponse.send(event, context, cfnresponse.FAILED, {}, "setup-guard", reason=ENDED)
                return
    cfnresponse.send(event, context, cfnresponse.SUCCESS, {}, "setup-guard")
`

func addSetupGuard(resources map[string]any, pkg *MarketplacePackage) error {
	for _, id := range []string{setupGuardID, setupGuardFunctionID, setupGuardRoleID} {
		if _, exists := resources[id]; exists {
			return fmt.Errorf("template already defines %s", id)
		}
	}

	checkURL := ""
	if pkg != nil && pkg.AgreementCheckURL != "" {
		checkURL = pkg.AgreementCheckURL
	} else {
		derived, err := defaultAgreementCheckURL(resources)
		if err != nil {
			return err
		}
		checkURL = derived
	}

	functionName := map[string]any{"Fn::Sub": "${AWS::StackName}-setup-guard"}
	resources[setupGuardRoleID] = map[string]any{
		"Type": "AWS::IAM::Role",
		"Properties": map[string]any{
			"AssumeRolePolicyDocument": map[string]any{
				"Version": "2012-10-17",
				"Statement": []any{
					map[string]any{
						"Effect":    "Allow",
						"Principal": map[string]any{"Service": "lambda.amazonaws.com"},
						"Action":    "sts:AssumeRole",
					},
				},
			},
			"Policies": []any{
				map[string]any{
					"PolicyName": "ReadSetupSecret",
					"PolicyDocument": map[string]any{
						"Version": "2012-10-17",
						"Statement": []any{
							map[string]any{
								"Effect":   "Allow",
								"Action":   []string{"secretsmanager:GetSecretValue", "secretsmanager:DescribeSecret"},
								"Resource": map[string]any{"Ref": MarketplaceSecretParam},
							},
							map[string]any{
								"Effect": "Allow",
								"Action": []string{"logs:CreateLogGroup", "logs:CreateLogStream", "logs:PutLogEvents"},
								"Resource": map[string]any{
									"Fn::Sub": "arn:${AWS::Partition}:logs:${AWS::Region}:${AWS::AccountId}:log-group:/aws/lambda/${AWS::StackName}-setup-guard:*",
								},
							},
						},
					},
				},
			},
		},
	}
	resources[setupGuardFunctionID] = map[string]any{
		"Type": "AWS::Lambda::Function",
		"Properties": map[string]any{
			"FunctionName": functionName,
			"Runtime":      "python3.12",
			"Handler":      "index.handler",
			"Timeout":      60,
			"Role":         map[string]any{"Fn::GetAtt": []any{setupGuardRoleID, "Arn"}},
			"Code":         map[string]any{"ZipFile": setupGuardCode},
			"Environment": map[string]any{
				"Variables": map[string]any{
					"NUON_SECRET_ARN":          map[string]any{"Ref": MarketplaceSecretParam},
					"NUON_SECRET_REGION":       secretRegion(),
					"NUON_AGREEMENT_CHECK_URL": checkURL,
				},
			},
		},
	}
	resources[setupGuardID] = map[string]any{
		"Type": "Custom::SetupGuard",
		"Properties": map[string]any{
			"ServiceToken": map[string]any{"Fn::GetAtt": []any{setupGuardFunctionID, "Arn"}},
		},
	}
	return nil
}

func defaultAgreementCheckURL(resources map[string]any) (string, error) {
	phoneHomeURL, err := phoneHomeURLVar(resources)
	if err != nil {
		return "", err
	}
	raw := ""
	switch v := phoneHomeURL.(type) {
	case string:
		raw = v
	case map[string]any:
		switch sub := v["Fn::Sub"].(type) {
		case string:
			raw = sub
		case []any:
			if len(sub) > 0 {
				raw, _ = sub[0].(string)
			}
		}
	}
	if idx := strings.Index(raw, "/v1/installs/"); idx > 0 {
		return raw[:idx] + "/v1/aws-marketplace/agreement-check", nil
	}
	return "", nil
}

func gateOnSetupGuard(resources map[string]any) {
	skip := map[string]bool{
		setupGuardID: true, setupGuardFunctionID: true, setupGuardRoleID: true,
		"WorkloadPermissionBoundary": true,
	}
	for _, logicalID := range sortedKeys(resources) {
		rsrc, ok := resources[logicalID].(map[string]any)
		if !ok || skip[logicalID] {
			continue
		}
		switch deps := rsrc["DependsOn"].(type) {
		case nil:
			rsrc["DependsOn"] = []any{setupGuardID}
		case string:
			rsrc["DependsOn"] = []any{deps, setupGuardID}
		case []any:
			rsrc["DependsOn"] = append(deps, setupGuardID)
		}
	}
}

const (
	deprovisionID         = "Deprovision"
	deprovisionFunctionID = "DeprovisionFunction"
	deprovisionRoleID     = "DeprovisionRole"
)

// A single invocation polls for up to ten minutes, then hands the event to a fresh
// invocation of itself, because tearing down a cluster outlasts Lambda's 15 minute cap.
// The custom resource times out after an hour.
const deprovisionCode = `import json
import os
import time

import boto3
import cfnresponse
import urllib3

http = urllib3.PoolManager()
POLL_SECONDS = 30
MAX_ERRORS = 10


def token():
    client = boto3.client("secretsmanager", region_name=os.environ["NUON_SECRET_REGION"])
    secret = client.get_secret_value(SecretId=os.environ["NUON_SECRET_ARN"])["SecretString"]
    return json.loads(secret)["phone_home_token"]


def deprovision(request_id):
    resp = http.request(
        "POST",
        os.environ["NUON_DEPROVISION_URL"],
        body=json.dumps({"request_id": request_id}).encode("utf-8"),
        headers={"Content-Type": "application/json", "Authorization": "Bearer " + token()},
        timeout=30.0,
    )
    if resp.status != 200:
        raise RuntimeError("HTTP %d %s" % (resp.status, resp.data[:300]))
    return json.loads(resp.data)


def handler(event, context):
    if event["RequestType"] != "Delete":
        cfnresponse.send(event, context, cfnresponse.SUCCESS, {}, "deprovision")
        return

    while context.get_remaining_time_in_millis() > (POLL_SECONDS + 60) * 1000:
        try:
            status = deprovision(event["RequestId"])
        except Exception as e:
            event["NuonErrors"] = event.get("NuonErrors", 0) + 1
            print("deprovision request failed:", e)
            if event["NuonErrors"] >= MAX_ERRORS:
                cfnresponse.send(event, context, cfnresponse.FAILED, {}, "deprovision", reason="Nuon deprovision request failed: %s" % e)
                return
            time.sleep(POLL_SECONDS)
            continue

        print("deprovision", status)
        if status["finished"]:
            if status["status"] == "success":
                cfnresponse.send(event, context, cfnresponse.SUCCESS, {}, "deprovision")
            else:
                reason = "Nuon deprovision %s ended as %s" % (status["workflow_id"], status["status"])
                cfnresponse.send(event, context, cfnresponse.FAILED, {}, "deprovision", reason=reason)
            return
        time.sleep(POLL_SECONDS)

    boto3.client("lambda").invoke(
        FunctionName=context.invoked_function_arn,
        InvocationType="Event",
        Payload=json.dumps(event).encode("utf-8"),
    )
`

// addDeprovision tears the install down through Nuon before CloudFormation deletes the
// stack. The runner needs its roles, and the boundary cannot be deleted while roles use
// it, so the Deprovision resource depends on everything else and is deleted first.
func addDeprovision(resources map[string]any) error {
	for _, id := range []string{deprovisionID, deprovisionFunctionID, deprovisionRoleID} {
		if _, exists := resources[id]; exists {
			return fmt.Errorf("template already defines %s", id)
		}
	}

	phoneHomeURL, err := phoneHomeURLVar(resources)
	if err != nil {
		return err
	}

	functionName := map[string]any{"Fn::Sub": "${AWS::StackName}-deprovision"}
	resources[deprovisionRoleID] = map[string]any{
		"Type": "AWS::IAM::Role",
		"Properties": map[string]any{
			"AssumeRolePolicyDocument": map[string]any{
				"Version": "2012-10-17",
				"Statement": []any{
					map[string]any{
						"Effect":    "Allow",
						"Principal": map[string]any{"Service": "lambda.amazonaws.com"},
						"Action":    "sts:AssumeRole",
					},
				},
			},
			"Policies": []any{
				map[string]any{
					"PolicyName": "Deprovision",
					"PolicyDocument": map[string]any{
						"Version": "2012-10-17",
						"Statement": []any{
							map[string]any{
								"Effect":   "Allow",
								"Action":   "secretsmanager:GetSecretValue",
								"Resource": map[string]any{"Ref": MarketplaceSecretParam},
							},
							map[string]any{
								"Effect": "Allow",
								"Action": "lambda:InvokeFunction",
								"Resource": map[string]any{
									"Fn::Sub": "arn:${AWS::Partition}:lambda:${AWS::Region}:${AWS::AccountId}:function:${AWS::StackName}-deprovision",
								},
							},
							map[string]any{
								"Effect": "Allow",
								"Action": []string{"logs:CreateLogGroup", "logs:CreateLogStream", "logs:PutLogEvents"},
								"Resource": map[string]any{
									"Fn::Sub": "arn:${AWS::Partition}:logs:${AWS::Region}:${AWS::AccountId}:log-group:/aws/lambda/${AWS::StackName}-deprovision:*",
								},
							},
						},
					},
				},
			},
		},
	}
	resources[deprovisionFunctionID] = map[string]any{
		"Type": "AWS::Lambda::Function",
		"Properties": map[string]any{
			"FunctionName": functionName,
			"Runtime":      "python3.12",
			"Handler":      "index.handler",
			"Timeout":      900,
			"Role":         map[string]any{"Fn::GetAtt": []any{deprovisionRoleID, "Arn"}},
			"Code":         map[string]any{"ZipFile": deprovisionCode},
			"Environment": map[string]any{
				"Variables": map[string]any{
					"NUON_DEPROVISION_URL": appendToSub(phoneHomeURL, "/deprovision"),
					"NUON_SECRET_ARN":      map[string]any{"Ref": MarketplaceSecretParam},
					"NUON_SECRET_REGION":   secretRegion(),
				},
			},
		},
	}
	resources[deprovisionID] = map[string]any{
		"Type": "Custom::Deprovision",
		"Properties": map[string]any{
			"ServiceToken":   map[string]any{"Fn::GetAtt": []any{deprovisionFunctionID, "Arn"}},
			"ServiceTimeout": 3600,
		},
	}
	return nil
}

func phoneHomeURLVar(resources map[string]any) (any, error) {
	for _, logicalID := range sortedKeys(resources) {
		rsrc, _ := resources[logicalID].(map[string]any)
		props, _ := rsrc["Properties"].(map[string]any)
		env, _ := props["Environment"].(map[string]any)
		vars, _ := env["Variables"].(map[string]any)
		if url, ok := vars[phoneHomeURLEnvVar]; ok {
			return url, nil
		}
	}
	return nil, fmt.Errorf("template has no phone home function, which uninstall calls back through")
}

func appendToSub(v any, suffix string) any {
	if s, ok := v.(string); ok {
		return s + suffix
	}
	node, _ := v.(map[string]any)
	sub, _ := node["Fn::Sub"].([]any)
	if len(sub) != 2 {
		return v
	}
	body, _ := sub[0].(string)
	return map[string]any{"Fn::Sub": []any{body + suffix, sub[1]}}
}

// deprovisionFirst makes Deprovision depend on every resource it must outlive.
// CloudFormation deletes dependents first, so it runs before anything is removed.
// DependsOn cannot name a conditional resource, so those are referenced through
// Fn::If in a property instead, which depends on them only when they exist.
func deprovisionFirst(resources map[string]any) {
	rsrc := resources[deprovisionID].(map[string]any)
	props := rsrc["Properties"].(map[string]any)
	deps, _ := rsrc["DependsOn"].([]any)
	var conditional []any
	for _, logicalID := range sortedKeys(resources) {
		switch logicalID {
		case deprovisionID, deprovisionFunctionID, deprovisionRoleID, setupGuardID:
			continue
		}
		other, _ := resources[logicalID].(map[string]any)
		if cond, ok := other["Condition"].(string); ok {
			conditional = append(conditional, map[string]any{
				"Fn::If": []any{cond, map[string]any{"Ref": logicalID}, map[string]any{"Ref": "AWS::NoValue"}},
			})
			continue
		}
		deps = append(deps, logicalID)
	}
	rsrc["DependsOn"] = deps
	if len(conditional) > 0 {
		props["Outlives"] = conditional
	}
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

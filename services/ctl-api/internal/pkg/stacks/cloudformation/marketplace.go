package cloudformation

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/nuonco/nuon/pkg/appbundle"
)

// MarketplaceSecretParam is the only per-buyer parameter of a marketplace template. AWS
// Marketplace Quick Launch writes the buyer's deployment parameters into a Secrets Manager
// secret in the buyer account and passes its ARN in by parameter name.
const MarketplaceSecretParam = "NuonInstallSecretArn"

const phoneHomeURLEnvVar = "NUON_PHONE_HOME_URL"

const (
	MarketplaceTemplateKeyPrefixProp = "aws_marketplace_template_key_prefix"
	MarketplaceStackIDProp           = "aws_marketplace_stack_id"
)

const (
	MarketplaceS3BucketNameParam   = "MPS3BucketName"
	MarketplaceS3BucketRegionParam = "MPS3BucketRegion"
	MarketplaceS3KeyPrefixParam    = "MPS3KeyPrefix"
)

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
		MarketplaceS3BucketNameParam: map[string]any{
			"Type":           "String",
			"Default":        p.S3BucketName,
			"AllowedPattern": `^[0-9a-z][0-9a-z.-]*[0-9a-z]$`,
			"Description":    "S3 bucket that holds the nested templates. Set by AWS Marketplace.",
		},
		MarketplaceS3BucketRegionParam: map[string]any{
			"Type":        "String",
			"Default":     p.S3BucketRegion,
			"Description": "Region of the bucket that holds the nested templates. Set by AWS Marketplace.",
		},
		MarketplaceS3KeyPrefixParam: map[string]any{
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
// against the copy of MarketplaceSecretParam that IdentitySnapshot takes at create.
//
// CloudFormation resolves those references in resource properties but not in custom resource
// properties or in the tags of a nested stack resource, so install-scoped nested stack tags are
// dropped (the nested stacks receive the install ID as a parameter and tag their own resources)
// and the phone-home URL is handed to the phone-home Lambda as an environment variable.
//
// With a package, every nested stack loads its template through the MPS3 parameters.
func ToMarketplaceTemplate(contents []byte, identities []MarketplaceIdentity, pkg *MarketplacePackage) ([]byte, error) {
	return ToMarketplaceTemplateWithOptions(contents, identities, MarketplaceOptions{Package: pkg})
}

// MarketplaceOptions are the vendor's choices that shape the compiled template.
type MarketplaceOptions struct {
	Package          *MarketplacePackage
	RepositoryPrefix string
	// ResourceTagDomain is nuon.co when empty.
	ResourceTagDomain string
	// WorkloadBoundaries replace the single boundary derived from the runner's policies,
	// which an app with many permissions cannot fit in one IAM policy.
	WorkloadBoundaries []WorkloadBoundary
}

func ToMarketplaceTemplateWithOptions(contents []byte, identities []MarketplaceIdentity, opts MarketplaceOptions) ([]byte, error) {
	pkg, resourceTagDomain := opts.Package, opts.ResourceTagDomain
	var doc map[string]any
	if err := json.Unmarshal(contents, &doc); err != nil {
		return nil, fmt.Errorf("decode template: %w", err)
	}
	if pkg != nil {
		if err := pkg.validate(); err != nil {
			return nil, err
		}
	}

	m := marketplaceRewriter{identities: identities, pkg: pkg, resourceTagDomain: resourceTagDomain}

	params, _ := doc["Parameters"].(map[string]any)
	if params == nil {
		params = map[string]any{}
		doc["Parameters"] = params
	}
	quoteZeroParameterDefaults(params)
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
	// Descriptions must be literal strings, so they name the region instead.
	if d, ok := doc["Description"].(string); ok {
		doc["Description"] = strings.ReplaceAll(d, appbundle.StackRegionPlaceholder, "the stack region")
	}
	if outs, ok := doc["Outputs"].(map[string]any); ok {
		for _, o := range outs {
			if out, ok := o.(map[string]any); ok {
				if d, ok := out["Description"].(string); ok {
					out["Description"] = strings.ReplaceAll(d, appbundle.StackRegionPlaceholder, "the stack region")
				}
			}
		}
	}
	for _, section := range []string{"Resources", "Outputs"} {
		if v, ok := doc[section]; ok {
			doc[section] = substituteStackRegion(v)
		}
	}
	for _, section := range sortedKeys(doc) {
		if section == "Resources" || section == "Outputs" {
			continue
		}
		raw, err := json.Marshal(doc[section])
		if err != nil {
			return nil, err
		}
		if strings.Contains(string(raw), appbundle.StackRegionPlaceholder) {
			return nil, fmt.Errorf("template %s references the stack region, which only resources and outputs can resolve per region", section)
		}
	}

	resources, _ := doc["Resources"].(map[string]any)
	if err := stripSupersededRoleBoundaries(doc, resources); err != nil {
		return nil, err
	}
	if err := m.nameUnnamedRoles(resources); err != nil {
		return nil, err
	}
	if err := scopeRunnerRolePolicies(doc, resources, m.installSentinel(), m.resourceTagDomain); err != nil {
		return nil, err
	}
	if opts.RepositoryPrefix != "" {
		if err := m.grantMarketplaceImagePull(resources, opts.RepositoryPrefix); err != nil {
			return nil, err
		}
	}
	if err := addDeclaredWorkloadBoundaries(resources, opts.WorkloadBoundaries, m.installSentinel(), InstallTagKey(m.resourceTagDomain)); err != nil {
		return nil, err
	}
	for _, logicalID := range sortedKeys(resources) {
		if m.contains(logicalID) {
			return nil, fmt.Errorf("resource logical ID %q contains an install identity", logicalID)
		}
		rsrc, ok := resources[logicalID].(map[string]any)
		if !ok {
			continue
		}
		if err := m.checkRoleName(logicalID, rsrc); err != nil {
			return nil, err
		}
		if err := m.rewriteResource(resources, logicalID, rsrc); err != nil {
			return nil, err
		}
	}

	if err := addSetupGuard(resources, pkg); err != nil {
		return nil, err
	}
	if err := addIdentitySnapshot(resources, InstallTagKey(m.resourceTagDomain)); err != nil {
		return nil, err
	}
	if err := addDeprovision(resources); err != nil {
		return nil, err
	}
	if len(opts.WorkloadBoundaries) > 0 {
		if err := finishDeclaredWorkloadBoundaries(resources, opts.WorkloadBoundaries, m.resourceTagDomain); err != nil {
			return nil, err
		}
	} else {
		if err := addWorkloadBoundary(resources); err != nil {
			return nil, err
		}
		if err := boundPolicyAttachGrants(resources); err != nil {
			return nil, err
		}
		if err := moveInlinePolicyOverflow(resources); err != nil {
			return nil, err
		}
	}
	reportMarketplaceTemplate(resources, pkg)
	startRunnerLast(resources)
	gateOnSetupGuard(resources)
	deprovisionFirst(resources)
	if err := validateResourceLimits("marketplace template", resources, worstCasePolicyDocumentChars); err != nil {
		return nil, err
	}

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
	if count := countUniqueDynamicReferences(doc); count > maxDynamicReferences {
		return nil, fmt.Errorf("template has %d unique dynamic references, over the %d CloudFormation limit", count, maxDynamicReferences)
	}
	return encoded, nil
}

// quoteZeroParameterDefaults works around the AWS Marketplace scan, which reads a numeric 0
// as a missing default and rejects the template. CloudFormation treats both the same.
func quoteZeroParameterDefaults(params map[string]any) {
	for _, raw := range params {
		if param, ok := raw.(map[string]any); ok && param["Default"] == float64(0) {
			param["Default"] = "0"
		}
	}
}

type marketplaceRewriter struct {
	identities        []MarketplaceIdentity
	pkg               *MarketplacePackage
	resourceTagDomain string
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

const (
	installIDSecretKey = "install_id"
	runnerIDSecretKey  = "runner_id"
)

const maxRoleNameChars = 64

// nameUnnamedRoles names every role without a RoleName <install ID>-<logical ID>.
// CloudFormation would otherwise generate <stack>-<logical ID>-<suffix>, which the Quick
// Launch role cannot create. IAM role names are unique regardless of case.
func (m marketplaceRewriter) nameUnnamedRoles(resources map[string]any) error {
	install := ""
	for _, id := range m.identities {
		if id.SecretKey == installIDSecretKey {
			install = id.Sentinel
			break
		}
	}

	taken := map[string]string{}
	var unnamed []string
	for _, logicalID := range sortedKeys(resources) {
		rsrc, ok := resources[logicalID].(map[string]any)
		if !ok || rsrc["Type"] != "AWS::IAM::Role" {
			continue
		}
		props, _ := rsrc["Properties"].(map[string]any)
		name, ok := props["RoleName"]
		if !ok || isNoValue(name) {
			unnamed = append(unnamed, logicalID)
			continue
		}
		if literal, ok := literalRoleName(name); ok {
			taken[strings.ToLower(literal)] = logicalID
		}
	}
	if len(unnamed) > 0 && install == "" {
		return fmt.Errorf("role %q has no RoleName and the template has no install ID to name it after: name IAM roles {{.nuon.install.id}}-<name>", unnamed[0])
	}

	for _, logicalID := range unnamed {
		suffix := logicalID
		if limit := maxRoleNameChars - len(install) - 1; len(suffix) > limit {
			suffix = suffix[:limit]
		}
		name := install + "-" + suffix
		if other, ok := taken[strings.ToLower(name)]; ok {
			return fmt.Errorf("roles %q and %q would both be named %q in a Marketplace template: give one an explicit RoleName {{.nuon.install.id}}-<name>", other, logicalID, name)
		}
		taken[strings.ToLower(name)] = logicalID

		rsrc := resources[logicalID].(map[string]any)
		props, _ := rsrc["Properties"].(map[string]any)
		if props == nil {
			props = map[string]any{}
			rsrc["Properties"] = props
		}
		props["RoleName"] = name
	}
	return nil
}

func literalRoleName(name any) (string, bool) {
	if literal, ok := literalTemplateURL(name); ok {
		return literal, true
	}
	if sub, isMap := name.(map[string]any); isMap && len(sub) == 1 {
		return literalSub(sub["Fn::Sub"])
	}
	return "", false
}

// checkRoleName rejects a role whose literal name the Quick Launch role cannot create.
// That policy only reaches roles named after the install or runner ID, because widening
// iam:CreateRole and iam:PassRole to every role name would let the stack role mint any
// role in the buyer account.
func (m marketplaceRewriter) checkRoleName(logicalID string, rsrc map[string]any) error {
	if rsrc["Type"] != "AWS::IAM::Role" {
		return nil
	}
	props, _ := rsrc["Properties"].(map[string]any)
	literal, ok := literalRoleName(props["RoleName"])
	if !ok {
		return fmt.Errorf("role %q has a RoleName that is not a literal string, so a Marketplace template cannot check that the Quick Launch role may create it: name IAM roles {{.nuon.install.id}}-<name>", logicalID)
	}
	for _, id := range m.identities {
		if (id.SecretKey == installIDSecretKey || id.SecretKey == runnerIDSecretKey) && strings.HasPrefix(literal, id.Sentinel) {
			return nil
		}
	}
	return fmt.Errorf("role %q is named %q, which the Marketplace Quick Launch role cannot create: name IAM roles {{.nuon.install.id}}-<name>", logicalID, literal)
}

func literalSub(sub any) (string, bool) {
	switch s := sub.(type) {
	case string:
		return s, true
	case []any:
		if len(s) == 2 {
			body, ok := s[0].(string)
			return body, ok
		}
	}
	return "", false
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
	vars["NUON_PHONE_HOME_SECRET_ARN"] = identitySecretARN()
	vars["NUON_PHONE_HOME_SECRET_REGION"] = map[string]any{"Ref": "AWS::Region"}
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
					"Resource": identitySecretARN(),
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
		if az, ok := node["Fn::GetAZs"].(string); ok && len(node) == 1 && az == appbundle.StackRegionPlaceholder {
			return map[string]any{"Fn::GetAZs": map[string]any{"Ref": "AWS::Region"}}
		}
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
		target := identitySecretRef(id.SecretKey)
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
		if az, ok := node["Fn::GetAZs"].(string); ok && len(node) == 1 && az == appbundle.StackRegionPlaceholder {
			return map[string]any{"Fn::GetAZs": map[string]any{"Ref": "AWS::Region"}}
		}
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
// role lives in the nested stack and is matched by its name suffix. The control-plane
// roles and Lambdas hold the deployment secret, so the boundary also refuses changes to
// them, assuming or passing their roles, and invoking their functions.
const workloadBoundaryID = "WorkloadPermissionBoundary"

func addWorkloadBoundary(resources map[string]any) error {
	const logicalID = workloadBoundaryID
	if _, exists := resources[logicalID]; exists {
		return fmt.Errorf("template already defines %s", logicalID)
	}

	unbounded := controlPlaneRoles(resources)
	allowed, err := boundaryAllowStatements(resources, unbounded)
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
						"Sid":    "DenyRoleWithoutBoundary",
						"Effect": "Deny",
						"Action": []string{
							"iam:CreateRole", "iam:CreateUser",
							"iam:PutRolePermissionsBoundary", "iam:PutUserPermissionsBoundary",
						},
						"Resource": "*",
						"Condition": map[string]any{
							"StringNotEquals": map[string]any{"iam:PermissionsBoundary": boundaryARN},
						},
					},
					map[string]any{
						"Sid":      "DenyBoundaryRemoval",
						"Effect":   "Deny",
						"Action":   []string{"iam:DeleteRolePermissionsBoundary", "iam:DeleteUserPermissionsBoundary"},
						"Resource": "*",
					},
					// Role actions never match the policy ARN and policy actions never match
					// the role ARNs, so one statement denies exactly what two would.
					map[string]any{
						"Sid":    "DenyRunnerAndBoundaryChanges",
						"Effect": "Deny",
						"Action": []string{
							"iam:AttachRolePolicy", "iam:CreatePolicyVersion", "iam:DeletePolicy*",
							"iam:DeleteRole*", "iam:DetachRolePolicy", "iam:PassRole", "iam:PutRole*",
							"iam:SetDefaultPolicyVersion", "iam:TagRole", "iam:UntagRole", "iam:Update*",
							"sts:AssumeRole",
						},
						"Resource": []any{
							map[string]any{"Fn::Sub": "arn:${AWS::Partition}:iam::*:role/*-runner-instance"},
							map[string]any{"Fn::Sub": "arn:${AWS::Partition}:iam::*:role/*-phone-home"},
							map[string]any{"Fn::Sub": "arn:${AWS::Partition}:iam::*:role/*-subnet-validator-role"},
							map[string]any{"Fn::Sub": "arn:${AWS::Partition}:iam::*:role/nuon-setup-guard-*"},
							map[string]any{"Fn::Sub": "arn:${AWS::Partition}:iam::*:role/nuon-deprovision-*"},
							boundaryARN,
						},
					},
					map[string]any{
						"Sid":    "DenyControlPlaneLambdas",
						"Effect": "Deny",
						"Action": []string{
							"lambda:UpdateFunction*", "lambda:PublishVersion", "lambda:*Alias",
							"lambda:AddPermission", "lambda:RemovePermission", "lambda:DeleteFunction*",
							"lambda:PutFunction*", "lambda:Invoke*",
						},
						"Resource": []any{
							map[string]any{"Fn::Sub": "arn:${AWS::Partition}:lambda:*:*:function:nuon-setup-guard-*"},
							map[string]any{"Fn::Sub": "arn:${AWS::Partition}:lambda:*:*:function:nuon-deprovision-*"},
							map[string]any{"Fn::Sub": "arn:${AWS::Partition}:lambda:*:*:function:*-RunnerPhoneHome-*"},
							map[string]any{"Fn::Sub": "arn:${AWS::Partition}:lambda:*:*:function:*-subnet-validator*"},
						},
					},
				),
			},
		},
	}

	policyLen, err := renderedPolicyDocumentLength(boundary)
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
		if !ok || rsrc["Type"] != "AWS::IAM::Role" || unbounded[logicalID] {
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

func reportMarketplaceTemplate(resources map[string]any, pkg *MarketplacePackage) {
	php, _ := resources["PhoneHomeProps"].(map[string]any)
	props, _ := php["Properties"].(map[string]any)
	if props == nil {
		return
	}
	props[MarketplaceStackIDProp] = map[string]any{"Ref": "AWS::StackId"}
	if pkg != nil {
		props[MarketplaceTemplateKeyPrefixProp] = map[string]any{"Ref": MarketplaceS3KeyPrefixParam}
	}
}

// controlPlaneRoles are the roles of the Lambdas this compiler adds or wires to the
// deployment secret. They read that secret, which holds the phone-home token, so their
// grants stay out of the workload boundary and the boundary is not applied to them:
// a role Terraform creates must never be able to read the secret.
func controlPlaneRoles(resources map[string]any) map[string]bool {
	roles := map[string]bool{setupGuardRoleID: true, deprovisionRoleID: true, identitySnapshotRoleID: true}
	for _, logicalID := range sortedKeys(resources) {
		rsrc, _ := resources[logicalID].(map[string]any)
		if rsrc["Type"] != "AWS::Lambda::Function" {
			continue
		}
		props, _ := rsrc["Properties"].(map[string]any)
		env, _ := props["Environment"].(map[string]any)
		vars, _ := env["Variables"].(map[string]any)
		if _, ok := vars[phoneHomeURLEnvVar]; !ok {
			continue
		}
		if role := getAttResource(props["Role"]); role != "" {
			roles[role] = true
		}
	}
	return roles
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

// boundaryAllowStatements is the union of what the roles in this template are
// allowed to do. The boundary caps every role at that union, so a role Terraform
// creates can never exceed what the install roles already hold. AWS managed policies
// cannot be read from the template, so a role that attaches one other than a known
// service-role policy is rejected: a boundary cannot be derived from it.
func boundaryAllowStatements(resources map[string]any, skip map[string]bool) ([]any, error) {
	roleIDs := map[string]bool{}
	for id, raw := range resources {
		if rsrc, ok := raw.(map[string]any); ok && rsrc["Type"] == "AWS::IAM::Role" && !skip[id] {
			roleIDs[id] = true
		}
	}

	var statements []any
	attached := map[string]bool{}
	for _, id := range sortedKeys(resources) {
		rsrc, ok := resources[id].(map[string]any)
		if !ok || rsrc["Type"] != "AWS::IAM::Role" || skip[id] {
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

	for _, id := range sortedKeys(attached) {
		rsrc, _ := resources[id].(map[string]any)
		if rsrc["Type"] != "AWS::IAM::ManagedPolicy" {
			return nil, fmt.Errorf("a role attaches %s, which is not a managed policy in this template: a Marketplace workload boundary can only be derived from policies it can read", id)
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
	return compactBoundaryStatements(dedupeStatements(statements))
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
		if arn, ok := literalManagedPolicyARN(node); ok {
			return collectManagedPolicy(roleID, arn, attached, statements)
		}
		return fmt.Errorf("role %s attaches a managed policy through %s, which cannot be bounded in a Marketplace template: use Ref to a policy in the template, or inline policies", roleID, canonicalJSONKey(node))
	}
	return nil
}

// literalManagedPolicyARN resolves an ARN built with Fn::Sub or Fn::Join whose only
// intrinsic is AWS::Partition, which is "aws" for every managed policy this compiler knows.
func literalManagedPolicyARN(node map[string]any) (string, bool) {
	if len(node) != 1 {
		return "", false
	}
	var arn string
	if sub, ok := node["Fn::Sub"]; ok {
		body, ok := literalSub(sub)
		if !ok {
			return "", false
		}
		arn = strings.ReplaceAll(body, "${AWS::Partition}", "aws")
		if subVarPattern.MatchString(arn) {
			return "", false
		}
		return arn, true
	}
	join, _ := node["Fn::Join"].([]any)
	if len(join) != 2 {
		return "", false
	}
	sep, _ := join[0].(string)
	parts, _ := join[1].([]any)
	if len(parts) == 0 {
		return "", false
	}
	strs := make([]string, 0, len(parts))
	for _, part := range parts {
		switch p := part.(type) {
		case string:
			strs = append(strs, p)
		case map[string]any:
			if ref, _ := p["Ref"].(string); len(p) == 1 && ref == "AWS::Partition" {
				strs = append(strs, "aws")
				continue
			}
			return "", false
		default:
			return "", false
		}
	}
	return strings.Join(strs, sep), true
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

const (
	setupGuardID         = "SetupGuard"
	setupGuardFunctionID = "SetupGuardFunction"
	setupGuardRoleID     = "SetupGuardRole"
)

// Names built from the stack GUID stay within the 64-character Lambda and IAM role
// limits whatever the buyer names the stack.
const (
	setupGuardName  = "nuon-setup-guard-${StackGuid}"
	deprovisionName = "nuon-deprovision-${StackGuid}"
)

func stackGUIDSub(body string) map[string]any {
	return map[string]any{"Fn::Sub": []any{body, map[string]any{
		"StackGuid": map[string]any{"Fn::Select": []any{2, map[string]any{"Fn::Split": []any{"/", map[string]any{"Ref": "AWS::StackId"}}}}},
	}}}
}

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
    try:
        check(event, context)
    except Exception:
        cfnresponse.send(event, context, cfnresponse.FAILED, {}, "setup-guard", reason=UNVERIFIED)


def check(event, context):
    req_type = event.get("RequestType")
    # On update the shared secret may already belong to another install, so only Create is checked.
    if req_type != "Create":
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
        if result.get("status") == "unknown":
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

	functionName := stackGUIDSub(setupGuardName)
	resources[setupGuardRoleID] = map[string]any{
		"Type": "AWS::IAM::Role",
		"Properties": map[string]any{
			"RoleName": stackGUIDSub(setupGuardName),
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
									"Fn::Sub": stackGUIDSub("arn:${AWS::Partition}:logs:${AWS::Region}:${AWS::AccountId}:log-group:/aws/lambda/" + setupGuardName + ":*")["Fn::Sub"],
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
	return "", fmt.Errorf("unable to derive the agreement check URL from the phone home URL")
}

const runnerStackID = "RunnerAutoScalingGroup"

// startRunnerLast creates the runner after the custom nested stacks, because the control plane
// rejects its login until the stack phones home. A stack that needs the runner keeps its order.
func startRunnerLast(resources map[string]any) {
	runner, ok := resources[runnerStackID].(map[string]any)
	if !ok {
		return
	}

	custom := map[string]bool{}
	deps := map[string]map[string]bool{}
	for id, raw := range resources {
		deps[id] = map[string]bool{}
		rsrc, _ := raw.(map[string]any)
		// DependsOn cannot name a conditional resource, so a conditional stack stays put.
		_, conditional := rsrc["Condition"]
		custom[id] = rsrc["Type"] == "AWS::CloudFormation::Stack" && id != "VPC" && id != runnerStackID && !conditional
		for _, dep := range extractAnyList(rsrc["DependsOn"]) {
			if name, ok := dep.(string); ok && !(custom[id] && name == runnerStackID) {
				deps[id][name] = true
			}
		}
		collectResourceDeps(rsrc["Properties"], resources, deps[id])
	}

	runnerDeps := extractAnyList(runner["DependsOn"])
	moved := false
	for _, id := range sortedKeys(custom) {
		if !custom[id] || dependsOnResource(deps, id, runnerStackID, map[string]bool{}) {
			continue
		}
		moved = true
		rsrc := resources[id].(map[string]any)
		var kept []any
		for _, dep := range extractAnyList(rsrc["DependsOn"]) {
			if dep != runnerStackID {
				kept = append(kept, dep)
			}
		}
		if len(kept) > 0 {
			rsrc["DependsOn"] = kept
		} else {
			delete(rsrc, "DependsOn")
		}
		if !slices.Contains(runnerDeps, any(id)) {
			runnerDeps = append(runnerDeps, id)
		}
	}
	if moved {
		runner["DependsOn"] = runnerDeps
	}
}

func dependsOnResource(deps map[string]map[string]bool, id, target string, seen map[string]bool) bool {
	if deps[id][target] {
		return true
	}
	seen[id] = true
	for dep := range deps[id] {
		if !seen[dep] && dependsOnResource(deps, dep, target, seen) {
			return true
		}
	}
	return false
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

	// CloudFormation caps one custom resource at an hour, so a longer uninstall is
	// waited on by several in turn. Only Deprovision, deleted last, fails on timeout.
	deprovisionExtraWaits = 5
)

func deprovisionWaitID(n int) string { return fmt.Sprintf("DeprovisionWait%d", n) }

func isDeprovisionWait(id string) bool {
	for n := 1; n <= deprovisionExtraWaits; n++ {
		if id == deprovisionWaitID(n) {
			return true
		}
	}
	return false
}

// A single invocation polls for up to ten minutes, then hands the event to a fresh
// invocation of itself, because tearing down a cluster outlasts Lambda's 15 minute cap.
const deprovisionCode = `import json
import os
import time

import boto3
import cfnresponse
import urllib3

http = urllib3.PoolManager()
POLL_SECONDS = 30
MAX_ERRORS = 10
DEADLINE_SECONDS = 3300


def token():
    client = boto3.client("secretsmanager", region_name=os.environ["NUON_SECRET_REGION"])
    secret = client.get_secret_value(SecretId=os.environ["NUON_SECRET_ARN"])["SecretString"]
    return json.loads(secret)["phone_home_token"]


def deprovision(event, hand_off=False):
    resp = http.request(
        "POST",
        os.environ["NUON_DEPROVISION_URL"],
        body=json.dumps({"request_id": event["RequestId"], "workflow_id": event.get("NuonWorkflowId", ""), "hand_off": hand_off}).encode("utf-8"),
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

    event.setdefault("NuonStartedAt", time.time())
    while context.get_remaining_time_in_millis() > (POLL_SECONDS + 60) * 1000 and time.time() - event["NuonStartedAt"] < DEADLINE_SECONDS:
        try:
            status = deprovision(event)
            event["NuonWorkflowId"] = status["workflow_id"]
        except Exception as e:
            event["NuonErrors"] = event.get("NuonErrors", 0) + 1
            print("deprovision request failed:", e)
            if event["NuonErrors"] >= MAX_ERRORS:
                cfnresponse.send(event, context, cfnresponse.FAILED, {}, "deprovision", reason="Nuon deprovision request failed: %s" % e)
                return
            time.sleep(POLL_SECONDS)
            continue

        event["NuonErrors"] = 0
        print("deprovision", status)
        if status["finished"]:
            if status["status"] == "success":
                cfnresponse.send(event, context, cfnresponse.SUCCESS, {}, "deprovision")
            else:
                reason = "Nuon deprovision %s ended as %s" % (status["workflow_id"], status["status"])
                cfnresponse.send(event, context, cfnresponse.FAILED, {}, "deprovision", reason=reason)
            return
        time.sleep(POLL_SECONDS)

    if time.time() - event["NuonStartedAt"] >= DEADLINE_SECONDS:
        if event["ResourceProperties"].get("OnTimeout") == "continue":
            try:
                deprovision(event, hand_off=True)
            except Exception as e:
                print("hand off failed:", e)
            cfnresponse.send(event, context, cfnresponse.SUCCESS, {}, "deprovision")
            return
        reason = "Nuon deprovision %s is still running. Wait for it to finish, or have it cancelled in Nuon if it is stuck, then retry Delete. Do not force delete this stack." % event.get("NuonWorkflowId", "")
        cfnresponse.send(event, context, cfnresponse.FAILED, {}, "deprovision", reason=reason)
        return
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
	ids := []string{deprovisionID, deprovisionFunctionID, deprovisionRoleID}
	for n := 1; n <= deprovisionExtraWaits; n++ {
		ids = append(ids, deprovisionWaitID(n))
	}
	for _, id := range ids {
		if _, exists := resources[id]; exists {
			return fmt.Errorf("template already defines %s", id)
		}
	}

	phoneHomeURL, err := phoneHomeURLVar(resources)
	if err != nil {
		return err
	}

	functionName := stackGUIDSub(deprovisionName)
	resources[deprovisionRoleID] = map[string]any{
		"Type": "AWS::IAM::Role",
		"Properties": map[string]any{
			"RoleName": stackGUIDSub(deprovisionName),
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
								"Resource": identitySecretARN(),
							},
							map[string]any{
								"Effect": "Allow",
								"Action": "lambda:InvokeFunction",
								"Resource": map[string]any{
									"Fn::Sub": stackGUIDSub("arn:${AWS::Partition}:lambda:${AWS::Region}:${AWS::AccountId}:function:" + deprovisionName)["Fn::Sub"],
								},
							},
							map[string]any{
								"Effect": "Allow",
								"Action": []string{"logs:CreateLogGroup", "logs:CreateLogStream", "logs:PutLogEvents"},
								"Resource": map[string]any{
									"Fn::Sub": stackGUIDSub("arn:${AWS::Partition}:logs:${AWS::Region}:${AWS::AccountId}:log-group:/aws/lambda/" + deprovisionName + ":*")["Fn::Sub"],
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
					"NUON_SECRET_ARN":      identitySecretARN(),
					"NUON_SECRET_REGION":   map[string]any{"Ref": "AWS::Region"},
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
	previous := deprovisionID
	for n := 1; n <= deprovisionExtraWaits; n++ {
		resources[deprovisionWaitID(n)] = map[string]any{
			"Type":      "Custom::Deprovision",
			"DependsOn": []any{previous},
			"Properties": map[string]any{
				"ServiceToken":   map[string]any{"Fn::GetAtt": []any{deprovisionFunctionID, "Arn"}},
				"ServiceTimeout": 3600,
				"OnTimeout":      "continue",
			},
		}
		previous = deprovisionWaitID(n)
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
		if isDeprovisionWait(logicalID) {
			continue
		}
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

const (
	maxDynamicReferences = 60
	dynamicRefPrefix     = "{{resolve:"
)

func countUniqueDynamicReferences(v any) int {
	refs := map[string]struct{}{}
	collectDynamicReferences(v, refs)
	return len(refs)
}

func collectDynamicReferences(v any, refs map[string]struct{}) {
	switch node := v.(type) {
	case string:
		for _, ref := range extractDynamicReferences(node) {
			refs[ref] = struct{}{}
		}
	case map[string]any:
		if len(node) == 1 {
			if sub, ok := node["Fn::Sub"]; ok {
				collectSubDynamicReferences(sub, refs)
				return
			}
			if join, ok := node["Fn::Join"]; ok {
				if joined, ok := renderJoin(join, refs); ok {
					for _, ref := range extractDynamicReferences(joined) {
						refs[ref] = struct{}{}
					}
					return
				}
			}
		}
		for k, child := range node {
			for _, ref := range extractDynamicReferences(k) {
				refs[ref] = struct{}{}
			}
			collectDynamicReferences(child, refs)
		}
	case map[string]string:
		for k, child := range node {
			for _, ref := range extractDynamicReferences(k) {
				refs[ref] = struct{}{}
			}
			for _, ref := range extractDynamicReferences(child) {
				refs[ref] = struct{}{}
			}
		}
	case []any:
		for _, child := range node {
			collectDynamicReferences(child, refs)
		}
	case []string:
		for _, child := range node {
			for _, ref := range extractDynamicReferences(child) {
				refs[ref] = struct{}{}
			}
		}
	}
}

func renderJoin(join any, refs map[string]struct{}) (string, bool) {
	args, ok := join.([]any)
	if !ok || len(args) != 2 {
		return "", false
	}
	parts, ok := args[1].([]any)
	if !ok {
		return "", false
	}
	delimiter, ok := args[0].(string)
	if !ok {
		return "", false
	}

	rendered := make([]string, 0, len(parts))
	for _, part := range parts {
		switch p := part.(type) {
		case string:
			rendered = append(rendered, p)
			continue
		case map[string]any:
			if nested, ok := p["Fn::Join"]; ok && len(p) == 1 {
				if joined, ok := renderJoin(nested, refs); ok {
					rendered = append(rendered, joined)
					continue
				}
			}
		}
		collectDynamicReferences(part, refs)
		encoded, _ := json.Marshal(part)
		sum := sha256.Sum256(encoded)
		rendered = append(rendered, "${"+hex.EncodeToString(sum[:8])+"}")
	}
	return strings.Join(rendered, delimiter), true
}

func collectSubDynamicReferences(sub any, refs map[string]struct{}) {
	switch s := sub.(type) {
	case string:
		for _, ref := range extractDynamicReferences(s) {
			refs[ref] = struct{}{}
		}
	case []any:
		if len(s) == 0 {
			return
		}
		var localVars map[string]string
		if len(s) > 1 {
			if rawVars, ok := s[1].(map[string]any); ok {
				localVars = make(map[string]string, len(rawVars))
				body, _ := s[0].(string)
				for k, v := range rawVars {
					if !subVarReferenced(body, k) {
						continue
					}
					for _, ref := range extractDynamicReferences(k) {
						refs[ref] = struct{}{}
					}
					collectDynamicReferences(v, refs)
					switch val := v.(type) {
					case string:
						localVars[k] = val
					case map[string]any:
						if len(val) == 1 {
							if refName, ok := val["Ref"].(string); ok {
								localVars[k] = "${" + refName + "}"
							}
						}
					}
				}
			} else {
				for _, child := range s[1:] {
					collectDynamicReferences(child, refs)
				}
			}
		}
		if body, ok := s[0].(string); ok {
			expanded := expandLocalSubVars(body, localVars)
			for _, ref := range extractDynamicReferences(expanded) {
				refs[ref] = struct{}{}
			}
		} else {
			collectDynamicReferences(s[0], refs)
		}
	default:
		collectDynamicReferences(sub, refs)
	}
}

func subVarReferenced(body, name string) bool {
	for _, match := range subVarPattern.FindAllStringSubmatch(body, -1) {
		if match[1] == name {
			return true
		}
	}
	return false
}

func expandLocalSubVars(body string, localVars map[string]string) string {
	if len(localVars) == 0 || !strings.Contains(body, "${") {
		return body
	}
	return subVarPattern.ReplaceAllStringFunc(body, func(match string) string {
		key := match[2 : len(match)-1]
		if val, ok := localVars[key]; ok {
			return val
		}
		return match
	})
}

func extractDynamicReferences(s string) []string {
	var refs []string
	for pos := 0; pos < len(s); {
		rel := strings.Index(s[pos:], dynamicRefPrefix)
		if rel < 0 {
			break
		}
		start := pos + rel
		j := start + len(dynamicRefPrefix)
		found := false
		for j < len(s) {
			if strings.HasPrefix(s[j:], "}}") {
				if j > start+len(dynamicRefPrefix) {
					refs = append(refs, s[start:j+2])
				}
				pos = j + 2
				found = true
				break
			}
			if strings.HasPrefix(s[j:], dynamicRefPrefix) {
				pos = j
				found = true
				break
			}
			if strings.HasPrefix(s[j:], "${") {
				end := strings.IndexByte(s[j+2:], '}')
				if end < 0 {
					j = len(s)
					break
				}
				j += 2 + end + 1
				continue
			}
			j++
		}
		if !found {
			pos = start + len(dynamicRefPrefix)
		}
	}
	return refs
}

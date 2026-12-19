package marketplacecheck

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	tfjson "github.com/hashicorp/terraform-json"
)

type nameRule struct {
	attr     string
	trim     string
	contains bool
}

func startsWith(attr string) nameRule { return nameRule{attr: attr} }
func contains(attr string) nameRule   { return nameRule{attr: attr, contains: true} }

// nameRules are the resources whose runner role grants go by name. They mirror
// runnerActionScopes in ctl-api's marketplace_policy_scope.go.
var nameRules = map[string]nameRule{
	"aws_iam_role":             contains("name"),
	"aws_iam_policy":           contains("name"),
	"aws_iam_instance_profile": contains("name"),
	"aws_ssm_parameter":        contains("name"),
	"aws_cloudwatch_log_group": contains("name"),

	"aws_s3_bucket":            startsWith("bucket"),
	"aws_dynamodb_table":       startsWith("name"),
	"aws_lambda_layer_version": startsWith("layer_name"),
	"aws_launch_configuration": startsWith("name"),
	"aws_kms_alias":            {attr: "name", trim: "alias/"},

	"aws_eks_cluster":                  startsWith("name"),
	"aws_eks_node_group":               startsWith("cluster_name"),
	"aws_eks_addon":                    startsWith("cluster_name"),
	"aws_eks_access_entry":             startsWith("cluster_name"),
	"aws_eks_fargate_profile":          startsWith("cluster_name"),
	"aws_eks_pod_identity_association": startsWith("cluster_name"),

	"aws_db_instance":                 startsWith("identifier"),
	"aws_db_subnet_group":             startsWith("name"),
	"aws_db_parameter_group":          startsWith("name"),
	"aws_db_option_group":             startsWith("name"),
	"aws_rds_cluster":                 startsWith("cluster_identifier"),
	"aws_rds_cluster_instance":        startsWith("identifier"),
	"aws_rds_cluster_parameter_group": startsWith("name"),
}

// CheckPlan checks the output of `terraform show -json <plan>`.
func CheckPlan(source string, data []byte, opts Options) (*Report, error) {
	var plan tfjson.Plan
	if err := json.Unmarshal(data, &plan); err != nil {
		return nil, fmt.Errorf("%s is not a Terraform plan in JSON, create it with `terraform show -json <plan file>`: %w", source, err)
	}
	if plan.PlannedValues == nil {
		return nil, fmt.Errorf("%s has no planned values, create it with `terraform show -json <plan file>`", source)
	}

	report := &Report{}
	for _, rc := range plan.ResourceChanges {
		if rc.Mode != tfjson.ManagedResourceMode || rc.Change == nil {
			continue
		}
		after, ok := rc.Change.After.(map[string]any)
		if !ok {
			continue
		}
		if !strings.HasPrefix(rc.Type, "aws_") && !strings.HasPrefix(rc.Type, "awscc_") {
			continue
		}
		unknown, _ := rc.Change.AfterUnknown.(map[string]any)
		report.Checked++
		r := plannedResource{report: report, opts: opts, source: source, address: rc.Address, kind: rc.Type, after: after, unknown: unknown, defaultTags: hasDefaultTags(plan.Config, rc)}
		r.checkBoundary()
		r.checkTag()
		r.checkName()
	}
	return report, nil
}

type plannedResource struct {
	report  *Report
	opts    Options
	source  string
	address string
	kind    string
	after   map[string]any
	unknown map[string]any
	// defaultTags is whether the resource's provider sets default_tags.
	defaultTags bool
}

var instanceKey = regexp.MustCompile(`\[(?:"(?:[^"\\]|\\.)*"|\d+)\]`)

func hasDefaultTags(cfg *tfjson.Config, rc *tfjson.ResourceChange) bool {
	if cfg == nil {
		return false
	}
	module := cfg.RootModule
	for _, call := range strings.Split(instanceKey.ReplaceAllString(rc.ModuleAddress, ""), ".") {
		if call == "" || call == "module" {
			continue
		}
		if module == nil || module.ModuleCalls[call] == nil {
			return false
		}
		module = module.ModuleCalls[call].Module
	}
	if module == nil {
		return false
	}
	for _, res := range module.Resources {
		if res.Mode != tfjson.ManagedResourceMode || res.Type != rc.Type || res.Name != rc.Name {
			continue
		}
		provider := cfg.ProviderConfigs[res.ProviderConfigKey]
		return provider != nil && provider.Expressions["default_tags"] != nil
	}
	return false
}

func (r plannedResource) add(severity Severity, rule Rule, format string, args ...any) {
	r.report.add(severity, rule, r.source, r.address, format, args...)
}

func (r plannedResource) isUnknown(attr string) bool {
	v, _ := r.unknown[attr].(bool)
	return v
}

func (r plannedResource) checkBoundary() {
	if r.kind != "aws_iam_role" && r.kind != "awscc_iam_role" {
		return
	}
	if arn, _ := r.after["permissions_boundary"].(string); arn != "" {
		return
	}
	if r.isUnknown("permissions_boundary") {
		r.add(SeverityWarning, RuleBoundary, "permissions_boundary isn't known until apply; check that it is a workload boundary of the install stack")
		return
	}
	r.add(SeverityError, RuleBoundary, "the role has no permissions_boundary; set it to the install stack's workload_boundary_arn")
}

func (r plannedResource) checkTag() {
	key := r.opts.tagKey()
	var got any
	var unknown, taggable bool
	switch {
	// Provider default_tags don't reach these two, so their own tags are what AWS gets.
	case r.kind == "aws_autoscaling_group":
		got, unknown, taggable = r.listTag("tag")
	case strings.HasPrefix(r.kind, "awscc_"):
		got, unknown, taggable = r.listTag("tags")
	default:
		got, unknown, taggable = r.mapTag()
	}
	if !taggable || got == r.opts.InstallID {
		return
	}
	if unknown {
		r.add(SeverityWarning, RuleTag, "the value of tag %s isn't known until apply", key)
		return
	}
	if got != nil {
		r.add(SeverityError, RuleTag, "tag %s is %q, not the install ID %q", key, got, r.opts.InstallID)
		return
	}
	hint := "set it in the AWS provider's default_tags"
	switch {
	case r.kind == "aws_autoscaling_group":
		hint = "add a tag block, because the AWS provider's default_tags don't apply to Auto Scaling groups"
	case strings.HasPrefix(r.kind, "awscc_"):
		hint = "set it in the resource's tags, because the awscc provider has no default_tags"
	}
	r.add(SeverityError, RuleTag, "tag %s is missing; %s", key, hint)
}

func (r plannedResource) mapTag() (got any, unknown, taggable bool) {
	key := r.opts.tagKey()
	_, known := r.after["tags_all"]
	pending, hasPending := r.unknown["tags_all"]
	if !known && !hasPending {
		return nil, false, false
	}
	for _, attr := range []string{"tags_all", "tags"} {
		if tags, ok := r.after[attr].(map[string]any); ok && tags[key] != nil {
			return tags[key], false, true
		}
	}
	if keys, ok := pending.(map[string]any); ok {
		unknown, _ = keys[key].(bool)
		return nil, unknown, true
	}
	// With no tags and no default_tags, Terraform also reports tags_all as known after apply.
	unknown, _ = pending.(bool)
	return nil, unknown && (r.defaultTags || r.isUnknown("tags")), true
}

func (r plannedResource) listTag(attr string) (got any, unknown, taggable bool) {
	v, known := r.after[attr]
	pending, hasPending := r.unknown[attr]
	if !known && !hasPending {
		return nil, false, false
	}
	tags, _ := v.([]any)
	for i, t := range tags {
		tag, _ := t.(map[string]any)
		if tag["key"] != r.opts.tagKey() {
			continue
		}
		if tag["value"] != nil {
			return tag["value"], false, true
		}
		if items, ok := pending.([]any); ok && i < len(items) {
			item, _ := items[i].(map[string]any)
			unknown, _ = item["value"].(bool)
		}
		return nil, unknown, true
	}
	unknown, _ = pending.(bool)
	return nil, unknown, true
}

func (r plannedResource) checkName() {
	rule, ok := nameRules[r.kind]
	if !ok {
		return
	}
	value, _ := r.after[rule.attr].(string)
	attr := rule.attr
	if value == "" {
		prefixAttr := rule.attr + "_prefix"
		if prefix, _ := r.after[prefixAttr].(string); prefix != "" {
			value, attr = prefix, prefixAttr
		}
	}
	if value == "" {
		r.add(SeverityWarning, RuleName, "%s isn't set or isn't known until apply; set one with the install ID in it", rule.attr)
		return
	}
	name := strings.TrimPrefix(value, rule.trim)
	if rule.contains {
		if !strings.Contains(name, r.opts.InstallID) {
			r.add(SeverityError, RuleName, "%s %q must contain the install ID", attr, value)
		}
		return
	}
	if !strings.HasPrefix(name, r.opts.InstallID) {
		r.add(SeverityError, RuleName, "%s %q must start with %q", attr, value, rule.trim+r.opts.InstallID)
	}
}

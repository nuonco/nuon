package marketplacecheck

import (
	"encoding/json"
	"io"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

var opts = Options{InstallID: "inlexample", TagDomain: "nuon.co"}

type object = map[string]any

func planFor(t *testing.T, kind string, after, unknown object, actions ...string) []byte {
	t.Helper()
	if len(actions) == 0 {
		actions = []string{"create"}
	}
	data, err := json.Marshal(object{
		"format_version": "1.2", "planned_values": object{"root_module": object{}},
		"resource_changes": []object{{
			"address": kind + ".this", "mode": "managed", "type": kind, "name": "this",
			"change": object{"actions": actions, "after": after, "after_unknown": unknown},
		}},
	})
	require.NoError(t, err)
	return data
}

func summary(r *Report) []string {
	out := []string{}
	for _, f := range r.Findings {
		out = append(out, string(f.Severity)+" "+string(f.Rule))
	}
	return out
}

func TestCheckPlan(t *testing.T) {
	tag := object{"install.nuon.co/id": "inlexample"}
	for _, tc := range []struct {
		name           string
		kind           string
		after, unknown object
		want           []string
	}{
		{"good role", "aws_iam_role", object{"name": "app-inlexample", "permissions_boundary": "arn:aws:iam::1:policy/b", "tags_all": tag}, nil, nil},
		{"bare role", "aws_iam_role", object{"name": "app", "permissions_boundary": nil, "tags_all": object{}}, nil,
			[]string{"error permissions-boundary", "error install-tag", "error naming"}},
		{"role values known after apply", "aws_iam_role", object{}, object{"name": true, "permissions_boundary": true, "tags": true, "tags_all": true},
			[]string{"warning permissions-boundary", "warning install-tag", "warning naming"}},
		{"another install's tag", "aws_sqs_queue", object{"tags_all": object{"install.nuon.co/id": "inlother"}}, nil, []string{"error install-tag"}},
		{"one unknown tag doesn't hide a missing one", "aws_sqs_queue", object{"tags_all": object{"a": "b"}}, object{"tags_all": object{"c": true}}, []string{"error install-tag"}},
		{"unknown value of the install tag", "aws_sqs_queue", object{"tags_all": object{}}, object{"tags_all": object{"install.nuon.co/id": true}}, []string{"warning install-tag"}},
		{"resource tag with unresolved tags_all", "aws_sqs_queue", object{"tags": tag}, object{"tags_all": true}, nil},
		{"no tags anywhere", "aws_sqs_queue", object{"tags": nil}, object{"tags_all": true}, []string{"error install-tag"}},
		{"untaggable resource", "aws_lambda_permission", object{"function_name": "x"}, object{"id": true}, nil},
		{"name prefix", "aws_iam_policy", object{"name_prefix": "inlexample-", "tags_all": tag}, object{"name": true}, nil},
		{"bucket must start with the install ID", "aws_s3_bucket", object{"bucket": "data-inlexample", "tags_all": tag}, nil, []string{"error naming"}},
		{"log group", "aws_cloudwatch_log_group", object{"name": "/aws/lambda/app-inlexample", "tags_all": tag}, nil, nil},
		{"tagged log group without the install ID", "aws_cloudwatch_log_group", object{"name": "/aws/lambda/app", "tags_all": tag}, nil, []string{"error naming"}},
		{"kms alias", "aws_kms_alias", object{"name": "alias/inlexample-key"}, nil, nil},
		{"bad kms alias", "aws_kms_alias", object{"name": "alias/key-inlexample"}, nil, []string{"error naming"}},
		{"asg ignores default tags", "aws_autoscaling_group", object{"name": "a", "tag": []object{}}, nil, []string{"error install-tag"}},
		{"asg tag block", "aws_autoscaling_group", object{"tag": []object{{"key": "install.nuon.co/id", "value": "inlexample"}}}, nil, nil},
		{"awscc without tags", "awscc_sqs_queue", object{"tags": nil}, nil, []string{"error install-tag"}},
		{"awscc with tags", "awscc_sqs_queue", object{"tags": []object{{"key": "install.nuon.co/id", "value": "inlexample"}}}, nil, nil},
		{"other providers are skipped", "random_id", object{"tags_all": object{}}, nil, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, err := CheckPlan("plan.json", planFor(t, tc.kind, tc.after, tc.unknown), opts)
			require.NoError(t, err)
			require.ElementsMatch(t, tc.want, summary(r))
		})
	}
}

func TestCheckPlanSkipsDeletesAndUsesTagDomain(t *testing.T) {
	r, err := CheckPlan("p", planFor(t, "aws_iam_role", nil, nil, "delete"), opts)
	require.NoError(t, err)
	require.Zero(t, r.Checked)

	data := planFor(t, "aws_sqs_queue", object{"tags_all": object{"install.example.com/id": "inlexample"}}, nil)
	r, err = CheckPlan("p", data, Options{InstallID: "inlexample", TagDomain: "example.com"})
	require.NoError(t, err)
	require.Empty(t, r.Findings)
	require.Equal(t, 1, r.Checked)
}

func TestCheckPlanRejectsOtherInput(t *testing.T) {
	for _, in := range []string{"not json", "{}", `{"format_version":"1.0","values":{}}`} {
		_, err := CheckPlan("plan.json", []byte(in), opts)
		require.ErrorContains(t, err, "terraform show -json")
	}
}

func TestCheckManifests(t *testing.T) {
	const controller = `
---
apiVersion: apps/v1
kind: Deployment
metadata: {name: lbc}
spec: {template: {spec: {containers: [{name: c, args: ["--default-tags=a=b,install.nuon.co/id=inlexample"]}]}}}
`
	const service = `
apiVersion: v1
kind: Service
metadata: {name: web}
spec: {type: LoadBalancer}
`
	for _, tc := range []struct {
		name, yaml string
		checked    int
		want       []string
	}{
		{"untagged service", service, 1, []string{"error install-tag"}},
		{"controller default tags cover it", service + controller, 1, nil},
		{"tagged service", `
apiVersion: v1
kind: Service
metadata:
  name: web
  annotations: {service.beta.kubernetes.io/aws-load-balancer-additional-resource-tags: "a=b, install.nuon.co/id=inlexample"}
spec: {type: LoadBalancer}`, 1, nil},
		{"cluster ip service", "apiVersion: v1\nkind: Service\nmetadata: {name: web}\nspec: {type: ClusterIP}", 0, nil},
		{"untagged alb ingress in a list", `
apiVersion: v1
kind: List
items:
- apiVersion: networking.k8s.io/v1
  kind: Ingress
  metadata: {name: web}
  spec: {ingressClassName: alb}`, 1, []string{"error install-tag"}},
		{"nginx ingress", "apiVersion: networking.k8s.io/v1\nkind: Ingress\nmetadata: {name: web}\nspec: {ingressClassName: nginx}", 0, nil},
		{"tagged ebs storage class", `
apiVersion: storage.k8s.io/v1
kind: StorageClass
metadata: {name: gp3}
provisioner: ebs.csi.aws.com
parameters: {tagSpecification_1: "install.nuon.co/id=inlexample"}`, 1, nil},
		{"node class of another install", `
apiVersion: karpenter.k8s.aws/v1
kind: EC2NodeClass
metadata: {name: default}
spec: {tags: {install.nuon.co/id: inlother}}`, 1, []string{"error install-tag"}},
		{"empty documents", "---\n---\n# nothing\n", 0, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, err := CheckManifests(map[string]io.Reader{"m.yaml": strings.NewReader(tc.yaml)}, []string{"m.yaml"}, opts)
			require.NoError(t, err)
			require.Equal(t, tc.checked, r.Checked)
			require.ElementsMatch(t, tc.want, summary(r))
		})
	}
}

func TestCheckPlanReadsProviderDefaultTags(t *testing.T) {
	const address = `module.a["x.y"].module.b[0]`
	for _, tc := range []struct {
		name, provider string
		want           []string
	}{
		{"default tags not known yet", "aws", []string{"warning install-tag"}},
		{"provider without default tags", "aws.untagged", []string{"error install-tag"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resource := object{"address": "aws_sqs_queue.q", "mode": "managed", "type": "aws_sqs_queue", "name": "q", "provider_config_key": tc.provider}
			b := object{"b": object{"module": object{"resources": []object{resource}}}}
			data, err := json.Marshal(object{
				"format_version": "1.2", "planned_values": object{},
				"resource_changes": []object{{
					"address": address + ".aws_sqs_queue.q", "module_address": address, "mode": "managed", "type": "aws_sqs_queue", "name": "q",
					"change": object{"actions": []string{"create"}, "after": object{"tags": nil}, "after_unknown": object{"tags_all": true}},
				}},
				"configuration": object{
					"provider_config": object{
						"aws":          object{"name": "aws", "expressions": object{"default_tags": []object{{"tags": object{"references": []string{"var.x"}}}}}},
						"aws.untagged": object{"name": "aws", "alias": "untagged"},
					},
					"root_module": object{"module_calls": object{"a": object{"module": object{"module_calls": b}}}},
				},
			})
			require.NoError(t, err)
			r, err := CheckPlan("p", data, opts)
			require.NoError(t, err)
			require.Equal(t, tc.want, summary(r))
		})
	}
}

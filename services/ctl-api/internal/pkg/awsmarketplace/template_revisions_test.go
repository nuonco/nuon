package awsmarketplace

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func quickLaunchOption(entity map[string]any) map[string]any {
	for _, o := range entity["Versions"].([]any)[0].(map[string]any)["DeliveryOptions"].([]any) {
		if opt := o.(map[string]any); opt["Id"] == "do-quicklaunch" {
			return opt
		}
	}
	return nil
}

func setTemplates(entity map[string]any, n int) {
	var templates []any
	for i := range n {
		templates = append(templates, map[string]any{
			"Type":        "CloudFormation@1.0",
			"Title":       fmt.Sprintf("Acme 2026-01-%02d", i+1),
			"TemplateUrl": fmt.Sprintf("https://awsmp-cft.s3.us-east-1.amazonaws.com/t%d/template.json", i),
		})
	}
	quickLaunchOption(entity)["DeploymentTemplates"] = templates
}

func changeTemplates(t *testing.T, change Change) []map[string]any {
	opts := change.Details.(map[string]any)["DeliveryOptions"].([]any)
	require.Len(t, opts, 1)
	details := opts[0].(map[string]any)["Details"].(map[string]any)["SaaSUrlDeliveryOptionDetails"].(map[string]any)
	var out []map[string]any
	for _, tpl := range details["DeploymentTemplates"].([]any) {
		out = append(out, tpl.(map[string]any))
	}
	return out
}

func TestQuickLaunchTemplateChangeLimit(t *testing.T) {
	entity := entityFixture(t)
	setTemplates(entity, MaxQuickLaunchTemplates-1)
	change, _, err := QuickLaunchTemplateChange("prod-acme", "", &DeploymentTemplate{Title: "new", TemplateURL: "https://x/t.json"}, DeliveryURLs{}, entity)
	require.NoError(t, err)
	assert.Len(t, changeTemplates(t, change), MaxQuickLaunchTemplates)

	setTemplates(entity, MaxQuickLaunchTemplates)
	_, _, err = QuickLaunchTemplateChange("prod-acme", "", &DeploymentTemplate{Title: "new", TemplateURL: "https://x/t.json"}, DeliveryURLs{}, entity)
	var limit *TemplateLimitError
	require.True(t, errors.As(err, &limit))
	assert.Equal(t, MaxQuickLaunchTemplates, limit.Count)

	_, _, err = QuickLaunchTemplateChange("prod-acme", "", nil, DeliveryURLs{LaunchURL: "https://example.com/l"}, entity)
	require.NoError(t, err)
}

func TestRetireQuickLaunchTemplateChange(t *testing.T) {
	entity := entityFixture(t)
	setTemplates(entity, 3)

	change, err := RetireQuickLaunchTemplateChange("prod-acme", "", "Acme 2026-01-02", entity)
	require.NoError(t, err)
	assert.Equal(t, "UpdateDeliveryOptions", change.ChangeType)
	templates := changeTemplates(t, change)
	require.Len(t, templates, 2)
	assert.Equal(t, "Acme 2026-01-01", templates[0]["Title"])
	assert.Equal(t, "Acme 2026-01-03", templates[1]["Title"])
	assert.Equal(t, "https://awsmp-cft.s3.us-east-1.amazonaws.com/t2/template.json", templates[1]["CloudFormationDetails"].(map[string]any)["TemplateUrl"])

	_, err = RetireQuickLaunchTemplateChange("prod-acme", "", "Acme missing", entity)
	assert.ErrorContains(t, err, "does not list")

	setTemplates(entity, 1)
	_, err = RetireQuickLaunchTemplateChange("prod-acme", "", "Acme 2026-01-01", entity)
	assert.ErrorContains(t, err, "only one")

	id, templates2, err := QuickLaunchTemplates(entity, "")
	require.NoError(t, err)
	assert.Equal(t, "do-quicklaunch", id)
	assert.Equal(t, []DeploymentTemplate{{Title: "Acme 2026-01-01", TemplateURL: "https://awsmp-cft.s3.us-east-1.amazonaws.com/t0/template.json"}}, templates2)
}

func TestParseTemplateURL(t *testing.T) {
	cases := map[string]TemplateLocation{
		"https://acme-pkg.s3.us-west-2.amazonaws.com/pkg/0123456789abcdef/template.json": {Bucket: "acme-pkg", Region: "us-west-2", KeyPrefix: "pkg/0123456789abcdef/"},
		"https://awsmp-cft.s3.amazonaws.com/abc/template.json":                           {Bucket: "awsmp-cft", Region: "us-east-1", KeyPrefix: "abc/"},
		"https://acme.pkg.s3-eu-west-1.amazonaws.com/a/b/template.json":                  {Bucket: "acme.pkg", Region: "eu-west-1", KeyPrefix: "a/b/"},
		"https://acme-pkg.s3.us-east-1.amazonaws.com/template.json":                      {Bucket: "acme-pkg", Region: "us-east-1"},
	}
	for raw, want := range cases {
		got, ok := ParseTemplateURL(raw)
		require.True(t, ok, raw)
		assert.Equal(t, want, got, raw)
	}
	for _, raw := range []string{"", "not a url", "https://example.com/template.json", "https://acme-pkg.s3.us-east-1.amazonaws.com/"} {
		_, ok := ParseTemplateURL(raw)
		assert.False(t, ok, raw)
	}
}

func TestStackUpdateURL(t *testing.T) {
	stackID := "arn:aws:cloudformation:us-west-2:111111111111:stack/nuon-install/0b5e6a70-1d2c-11ef-9c1b-0a1b2c3d4e5f"
	got, err := StackUpdateURL("us-west-2", stackID, "https://awsmp-cft.s3.amazonaws.com/rev2/template.json")
	require.NoError(t, err)

	base, fragment, ok := strings.Cut(got, "#")
	require.True(t, ok)
	assert.Equal(t, "https://us-west-2.console.aws.amazon.com/cloudformation/home?region=us-west-2", base)
	route, query, ok := strings.Cut(fragment, "?")
	require.True(t, ok)
	assert.Equal(t, "/stacks/update/template", route)
	q, err := url.ParseQuery(query)
	require.NoError(t, err)
	assert.Equal(t, stackID, q.Get("stackId"))
	assert.Equal(t, "https://awsmp-cft.s3.amazonaws.com/rev2/template.json", q.Get("templateURL"))
	assert.Equal(t, "awsmp-cft", q.Get("param_MPS3BucketName"))
	assert.Equal(t, "us-east-1", q.Get("param_MPS3BucketRegion"))
	assert.Equal(t, "rev2/", q.Get("param_MPS3KeyPrefix"))

	_, err = StackUpdateURL("", stackID, "https://awsmp-cft.s3.amazonaws.com/rev2/template.json")
	assert.Error(t, err)
	_, err = StackUpdateURL("us-west-2", stackID, "https://example.com/template.json")
	assert.Error(t, err)

	for name, tc := range map[string][2]string{
		"region mismatch":       {"eu-west-1", stackID},
		"region injects host":   {"evil.example.com#", stackID},
		"not an arn":            {"us-west-2", "nuon-install"},
		"stack injects host":    {"evil.example.com", "arn:aws:cloudformation:evil.example.com:111111111111:stack/a/0b5e6a70-1d2c-11ef-9c1b-0a1b2c3d4e5f"},
		"not a stack arn":       {"us-west-2", "arn:aws:s3:us-west-2:111111111111:stack/a/0b5e6a70-1d2c-11ef-9c1b-0a1b2c3d4e5f"},
		"govcloud console host": {"us-gov-west-1", "arn:aws-us-gov:cloudformation:us-gov-west-1:111111111111:stack/a/0b5e6a70-1d2c-11ef-9c1b-0a1b2c3d4e5f"},
	} {
		_, err := StackUpdateURL(tc[0], tc[1], "https://awsmp-cft.s3.amazonaws.com/rev2/template.json")
		assert.Error(t, err, name)
	}
}

func TestValidRegionAndStackARN(t *testing.T) {
	for _, r := range []string{"us-east-1", "eu-central-2", "ap-southeast-5", "us-gov-west-1", "cn-north-1", "us-iso-east-1", "us-isob-east-1"} {
		assert.True(t, ValidRegion(r), r)
	}
	for _, r := range []string{"", "us-east", "US-EAST-1", "evil.com", "us-east-1.evil.com", "us-east-1/x", "us-east-1 "} {
		assert.False(t, ValidRegion(r), r)
	}

	stack, ok := ParseStackARN("arn:aws-us-gov:cloudformation:us-gov-west-1:111111111111:stack/nuon-install/0b5e6a70-1d2c-11ef-9c1b-0a1b2c3d4e5f")
	require.True(t, ok)
	assert.Equal(t, StackARN{Partition: "aws-us-gov", Region: "us-gov-west-1"}, stack)
	for _, raw := range []string{
		"",
		"arn:aws:cloudformation:us-west-2:111111111111:stack/nuon-install/abc",
		"arn:aws:cloudformation:us-west-2:11111111111:stack/nuon-install/0b5e6a70-1d2c-11ef-9c1b-0a1b2c3d4e5f",
		"arn:aws:cloudformation:us-west-2:111111111111:stackset/nuon-install/0b5e6a70-1d2c-11ef-9c1b-0a1b2c3d4e5f",
		"arn:aws:cloudformation:us-west-2:111111111111:stack/1install/0b5e6a70-1d2c-11ef-9c1b-0a1b2c3d4e5f",
		"arn:aws:cloudformation:us-west-2:111111111111:stack/nuon-install/0b5e6a70-1d2c-11ef-9c1b-0a1b2c3d4e5f/x",
		"arn:aws:cloudformation:uswest2:111111111111:stack/nuon-install/0b5e6a70-1d2c-11ef-9c1b-0a1b2c3d4e5f",
	} {
		_, ok := ParseStackARN(raw)
		assert.False(t, ok, raw)
	}
}

func TestQuickLaunchTemplateChangeRetiring(t *testing.T) {
	entity := entityFixture(t)
	setTemplates(entity, MaxQuickLaunchTemplates)
	change, _, err := QuickLaunchTemplateChangeRetiring("prod-acme", "", &DeploymentTemplate{Title: "new", TemplateURL: "https://x/t.json"},
		[]string{"Acme 2026-01-20", "Acme 2026-01-19"}, DeliveryURLs{}, entity)
	require.NoError(t, err)
	templates := changeTemplates(t, change)
	require.Len(t, templates, MaxQuickLaunchTemplates-1)
	assert.Equal(t, "new", templates[0]["Title"])
	assert.Equal(t, "Acme 2026-01-01", templates[1]["Title"])
	assert.Equal(t, "Acme 2026-01-18", templates[len(templates)-1]["Title"])

	_, _, err = QuickLaunchTemplateChangeRetiring("prod-acme", "", &DeploymentTemplate{Title: "new", TemplateURL: "https://x/t.json"},
		[]string{"Acme missing"}, DeliveryURLs{}, entity)
	assert.ErrorContains(t, err, "does not list")
}

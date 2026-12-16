package marketplacepackage

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/nuonco/nuon/pkg/config"
	"github.com/nuonco/nuon/services/ctl-api/internal"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/awsmarketplace/listings"
)

func TestNestedTemplateKey(t *testing.T) {
	cases := []struct {
		name   string
		source string
		want   string
	}{
		{"vpc", "https://example.com/aws/v0.4.0/vpc.yaml", "vpc.yaml"},
		{"runner", "https://example.com/aws/runner.json", "runner.json"},
		{"custom-db", "https://example.com/stacks/db.template", "custom-db.template"},
		{"runner", "https://example.com/aws/runner", "runner.yaml"},
	}
	for _, tc := range cases {
		require.Equal(t, tc.want, nestedTemplateKey(tc.name, tc.source))
	}
}

func TestFilesShipCheckedTemplates(t *testing.T) {
	checked := []byte("Resources:\n  B:\n    Type: AWS::S3::Bucket\n")
	files, err := Files([]byte("{}"), []NestedTemplate{
		{key: "custom-db.yaml", source: "https://example.com/db.yaml", custom: true, data: checked},
	})
	require.NoError(t, err)
	require.Len(t, files, 2)
	require.Equal(t, listings.RootTemplateKey, files[0].Key)
	require.Equal(t, "custom-db.yaml", files[1].Key)
	require.Equal(t, checked, files[1].Data)

	_, err = Files([]byte("{}"), []NestedTemplate{
		{key: "custom-db.yaml", source: "https://example.com/db.yaml", custom: true},
	})
	require.ErrorContains(t, err, "was not checked")
}

const publishedNestedTemplateURL = internal.DefaultAWSMarketplaceNestedTemplateURLPrefix + "v0.4.0/"

func nestedTemplateAllowlistPackager(prefixes ...string) *Packager {
	return &Packager{cfg: &internal.Config{AWSMarketplaceNestedTemplateURLPrefixes: prefixes}}
}

func nestedTemplateStackConfig(vpcURL, runnerURL string) app.AppStackConfig {
	return app.AppStackConfig{VPCNestedTemplateURL: vpcURL, RunnerNestedTemplateURL: runnerURL}
}

func TestNestedTemplatesAllowlist(t *testing.T) {
	p := nestedTemplateAllowlistPackager(internal.DefaultAWSMarketplaceNestedTemplateURLPrefix)

	nested, err := p.nestedTemplates(&app.AppConfig{
		StackConfig: nestedTemplateStackConfig(publishedNestedTemplateURL+"vpc.yaml", publishedNestedTemplateURL+"runner.yaml"),
	})
	require.NoError(t, err)
	require.Len(t, nested, 2)

	_, err = p.nestedTemplates(&app.AppConfig{
		StackConfig: nestedTemplateStackConfig("https://templates.example.com/vpc.yaml", publishedNestedTemplateURL+"runner.yaml"),
	})
	require.ErrorContains(t, err, "vpc_nested_template_url")
	require.ErrorContains(t, err, "https://templates.example.com/vpc.yaml")
	require.ErrorContains(t, err, internal.DefaultAWSMarketplaceNestedTemplateURLPrefix)
	require.ErrorContains(t, err, "AWS_MARKETPLACE_NESTED_TEMPLATE_URL_PREFIXES")

	_, err = p.nestedTemplates(&app.AppConfig{
		StackConfig: nestedTemplateStackConfig(publishedNestedTemplateURL+"vpc.yaml", "https://templates.example.com/runner.yaml"),
	})
	require.ErrorContains(t, err, "runner_nested_template_url")
}

func TestNestedTemplatesAllowlistExtraPrefix(t *testing.T) {
	p := nestedTemplateAllowlistPackager(internal.DefaultAWSMarketplaceNestedTemplateURLPrefix, "https://templates.example.com/acme/")
	_, err := p.nestedTemplates(&app.AppConfig{
		StackConfig: nestedTemplateStackConfig("https://templates.example.com/acme/vpc.yaml", publishedNestedTemplateURL+"runner.yaml"),
	})
	require.NoError(t, err)
}

func TestNestedTemplatesAllowlistSkipsCustomStacks(t *testing.T) {
	p := nestedTemplateAllowlistPackager(internal.DefaultAWSMarketplaceNestedTemplateURLPrefix)
	p.cfg.AWSCloudFormationStackTemplateBaseURL = "https://templates.example.com/stacks"
	nested, err := p.nestedTemplates(&app.AppConfig{
		StackConfig: app.AppStackConfig{
			VPCNestedTemplateURL:    publishedNestedTemplateURL + "vpc.yaml",
			RunnerNestedTemplateURL: publishedNestedTemplateURL + "runner.yaml",
			CustomNestedStacks:      []config.CustomNestedStack{{Name: "db", TemplateURL: "https://vendor.example.com/db.yaml"}},
		},
	})
	require.NoError(t, err)
	require.Len(t, nested, 3)
	require.True(t, nested[2].custom)
}

func TestNestedTemplatesAllowlistEmpty(t *testing.T) {
	p := nestedTemplateAllowlistPackager()
	_, err := p.nestedTemplates(&app.AppConfig{
		StackConfig: nestedTemplateStackConfig(publishedNestedTemplateURL+"vpc.yaml", publishedNestedTemplateURL+"runner.yaml"),
	})
	require.ErrorContains(t, err, "none configured")
}

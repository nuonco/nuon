package urlprefix

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const nuonPrefix = "https://nuon-artifacts.s3.us-west-2.amazonaws.com/aws-cloudformation-templates/"

func TestMatches(t *testing.T) {
	cases := []struct {
		name     string
		prefixes []string
		url      string
		want     bool
	}{
		{"published template", []string{nuonPrefix}, nuonPrefix + "v0.4.0/vpc.yaml", true},
		{"uppercase host", []string{nuonPrefix}, "https://NUON-ARTIFACTS.s3.us-west-2.amazonaws.com/aws-cloudformation-templates/vpc.yaml", true},
		{"second prefix matches", []string{nuonPrefix, "https://templates.example.com/acme/"}, "https://templates.example.com/acme/vpc.yaml", true},
		{"prefix without trailing slash", []string{"https://templates.example.com/acme"}, "https://templates.example.com/acme/vpc.yaml", true},
		{"other bucket", []string{nuonPrefix}, "https://acme-templates.s3.us-west-2.amazonaws.com/aws-cloudformation-templates/vpc.yaml", false},
		{"same bucket other path", []string{nuonPrefix}, "https://nuon-artifacts.s3.us-west-2.amazonaws.com/runner/init.sh", false},
		{"host suffix trick", []string{nuonPrefix}, "https://nuon-artifacts.s3.us-west-2.amazonaws.com.example.com/aws-cloudformation-templates/vpc.yaml", false},
		{"host prefix trick", []string{nuonPrefix}, "https://evil-nuon-artifacts.s3.us-west-2.amazonaws.com/aws-cloudformation-templates/vpc.yaml", false},
		{"http", []string{nuonPrefix}, "http://nuon-artifacts.s3.us-west-2.amazonaws.com/aws-cloudformation-templates/vpc.yaml", false},
		{"userinfo host swap", []string{nuonPrefix}, "https://nuon-artifacts.s3.us-west-2.amazonaws.com@example.com/aws-cloudformation-templates/vpc.yaml", false},
		{"userinfo on allowed host", []string{nuonPrefix}, "https://user:pass@nuon-artifacts.s3.us-west-2.amazonaws.com/aws-cloudformation-templates/vpc.yaml", false},
		{"query", []string{nuonPrefix}, nuonPrefix + "vpc.yaml?versionId=1", false},
		{"empty query marker", []string{nuonPrefix}, nuonPrefix + "vpc.yaml?", false},
		{"fragment", []string{nuonPrefix}, nuonPrefix + "vpc.yaml#x", false},
		{"traversal out of prefix", []string{nuonPrefix}, nuonPrefix + "../runner/init.sh", false},
		{"traversal back into prefix", []string{nuonPrefix}, nuonPrefix + "v1/../vpc.yaml", false},
		{"encoded traversal", []string{nuonPrefix}, nuonPrefix + "%2e%2e/runner/init.sh", false},
		{"encoded slash traversal", []string{nuonPrefix}, nuonPrefix + "v1%2f..%2f..%2frunner/init.sh", false},
		{"double slash", []string{nuonPrefix}, nuonPrefix + "/vpc.yaml", false},
		{"backslash", []string{nuonPrefix}, nuonPrefix + "v1\\..\\vpc.yaml", false},
		{"sibling directory sharing the prefix text", []string{"https://templates.example.com/acme"}, "https://templates.example.com/acme-other/vpc.yaml", false},
		{"prefix directory itself", []string{nuonPrefix}, nuonPrefix, false},
		{"different port", []string{nuonPrefix}, "https://nuon-artifacts.s3.us-west-2.amazonaws.com:8443/aws-cloudformation-templates/vpc.yaml", false},
		{"no prefixes", nil, nuonPrefix + "vpc.yaml", false},
		{"blank prefix only", []string{" "}, nuonPrefix + "vpc.yaml", false},
		{"empty url", []string{nuonPrefix}, "", false},
		{"relative url", []string{nuonPrefix}, "/aws-cloudformation-templates/vpc.yaml", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, Matches(tc.prefixes, tc.url))
		})
	}
}

func TestValidate(t *testing.T) {
	require.NoError(t, Validate([]string{nuonPrefix, "https://templates.example.com", "", "https://templates.example.com/a/b"}))

	for _, bad := range []string{
		"http://templates.example.com/",
		"templates.example.com/acme/",
		"https:///acme/",
		"https://user@templates.example.com/",
		"https://templates.example.com/acme/?x=1",
		"https://templates.example.com/acme/#x",
		"https://templates.example.com/acme/../other/",
		"https://templates.example.com//acme/",
	} {
		assert.Error(t, Validate([]string{bad}), bad)
	}
}

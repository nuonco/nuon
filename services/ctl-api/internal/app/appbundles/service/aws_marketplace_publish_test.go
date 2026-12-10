package service

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestMarketplacePackageHash(t *testing.T) {
	a := []marketplacePackageFile{
		{key: "template.json", data: []byte(`{"Tags":"apcfirst00000000000000000"}`)},
		{key: "vpc.yaml", data: []byte("vpc")},
	}
	b := []marketplacePackageFile{
		{key: "vpc.yaml", data: []byte("vpc")},
		{key: "template.json", data: []byte(`{"Tags":"apcsecond0000000000000000"}`)},
	}
	assert.Equal(t, marketplacePackageHash(a, "apcfirst00000000000000000"), marketplacePackageHash(b, "apcsecond0000000000000000"))

	c := []marketplacePackageFile{
		{key: "template.json", data: []byte(`{"Tags":"apcfirst00000000000000000","New":true}`)},
		{key: "vpc.yaml", data: []byte("vpc")},
	}
	assert.NotEqual(t, marketplacePackageHash(a, "apcfirst00000000000000000"), marketplacePackageHash(c, "apcfirst00000000000000000"))

	moved := []marketplacePackageFile{
		{key: "template.jso", data: []byte(`n{"Tags":"apcfirst00000000000000000"}`)},
		{key: "vpc.yaml", data: []byte("vpc")},
	}
	assert.NotEqual(t, marketplacePackageHash(a, "x"), marketplacePackageHash(moved, "x"))
}

func TestMarketplaceLatestPackageSubmittedTo(t *testing.T) {
	latest := &marketplaceLatestPackage{Hash: "abc", SubmittedHash: "abc", SubmittedProductID: "prod-acme1"}
	assert.True(t, latest.submittedTo("abc", "prod-acme1"))
	assert.False(t, latest.submittedTo("abc", "prod-acme2"))
	assert.False(t, latest.submittedTo("def", "prod-acme1"))
	assert.False(t, (&marketplaceLatestPackage{Hash: "abc", SubmittedHash: "abc"}).submittedTo("abc", "prod-acme1"))
	assert.False(t, (*marketplaceLatestPackage)(nil).submittedTo("abc", "prod-acme1"))
}

func TestMarketplaceTemplateRequestToken(t *testing.T) {
	a := marketplaceTemplateRequestToken("prod-acme1", "abc")
	assert.Len(t, a, 36)
	assert.Equal(t, a, marketplaceTemplateRequestToken("prod-acme1", "abc"))
	assert.NotEqual(t, a, marketplaceTemplateRequestToken("prod-acme2", "abc"))
	assert.NotEqual(t, a, marketplaceTemplateRequestToken("prod-acme1", "abd"))
}

func TestMarketplaceObjectURL(t *testing.T) {
	assert.Equal(t, "https://acme-pkg.s3.us-west-2.amazonaws.com/pkg/abc/template.json", marketplaceObjectURL("acme-pkg", "us-west-2", "pkg/abc/template.json"))
}

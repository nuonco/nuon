package listings

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/awsmarketplace"
)

func TestPackageHash(t *testing.T) {
	a := []PackageFile{
		{Key: "template.json", Data: []byte(`{"Tags":"apcfirst00000000000000000"}`)},
		{Key: "vpc.yaml", Data: []byte("vpc")},
	}
	b := []PackageFile{
		{Key: "vpc.yaml", Data: []byte("vpc")},
		{Key: "template.json", Data: []byte(`{"Tags":"apcsecond0000000000000000"}`)},
	}
	assert.Equal(t, packageHash(a, "apcfirst00000000000000000"), packageHash(b, "apcsecond0000000000000000"))

	c := []PackageFile{
		{Key: "template.json", Data: []byte(`{"Tags":"apcfirst00000000000000000","New":true}`)},
		{Key: "vpc.yaml", Data: []byte("vpc")},
	}
	assert.NotEqual(t, packageHash(a, "apcfirst00000000000000000"), packageHash(c, "apcfirst00000000000000000"))

	moved := []PackageFile{
		{Key: "template.jso", Data: []byte(`n{"Tags":"apcfirst00000000000000000"}`)},
		{Key: "vpc.yaml", Data: []byte("vpc")},
	}
	assert.NotEqual(t, packageHash(a, "x"), packageHash(moved, "x"))
}

func TestLatestPackageSubmittedTo(t *testing.T) {
	latest := &LatestPackage{Hash: "abc", SubmittedHash: "abc", SubmittedProductID: "prod-acme1"}
	assert.True(t, latest.submittedTo("abc", "prod-acme1"))
	assert.False(t, latest.submittedTo("abc", "prod-acme2"))
	assert.False(t, latest.submittedTo("def", "prod-acme1"))
	assert.False(t, (&LatestPackage{Hash: "abc", SubmittedHash: "abc"}).submittedTo("abc", "prod-acme1"))
	assert.False(t, (*LatestPackage)(nil).submittedTo("abc", "prod-acme1"))
}

func TestObjectURL(t *testing.T) {
	assert.Equal(t, "https://acme-pkg.s3.us-west-2.amazonaws.com/pkg/abc/template.json", objectURL("acme-pkg", "us-west-2", "pkg/abc/template.json"))
}

type memBucket struct {
	objects map[string][]byte
	puts    []string
}

func (b *memBucket) Get(_ context.Context, key string, _ int64) ([]byte, error) {
	return b.objects[key], nil
}

func (b *memBucket) Put(_ context.Context, key string, data []byte) error {
	b.puts = append(b.puts, key)
	b.objects[key] = append([]byte(nil), data...)
	return nil
}

type stageFixture struct {
	bucket    *memBucket
	template  string
	prefixes  []string
	sellerErr error
	deps      StageDeps
}

func newStageFixture() *stageFixture {
	f := &stageFixture{bucket: &memBucket{objects: map[string][]byte{}}, template: `{"Resources":{}}`}
	f.deps = StageDeps{
		Compile: func(_ context.Context, prefix, _ string) ([]PackageFile, error) {
			f.prefixes = append(f.prefixes, prefix)
			return []PackageFile{
				{Key: RootTemplateKey, Data: []byte(f.template)},
				{Key: "vpc.yaml", Data: []byte("vpc")},
			}, nil
		},
		Seller: func(context.Context) (Bucket, awsmarketplace.CatalogClient, error) {
			return f.bucket, nil, f.sellerErr
		},
	}
	return f
}

var stageMP = &app.AppAWSMarketplaceConfig{AppConfigID: "apcacme000000000000000000", PackageBucketName: "acme-pkg"}

func TestStageUploadsChangedPackage(t *testing.T) {
	f := newStageFixture()
	out, err := Stage(context.Background(), f.deps, stageMP, StageRequest{})
	require.NoError(t, err)

	assert.True(t, out.Changed)
	assert.Empty(t, out.PreviousHash)
	assert.Equal(t, "acme-pkg", out.Bucket)
	assert.Equal(t, awsmarketplace.Region, out.BucketRegion)
	assert.Equal(t, "pkg/"+out.Hash[:16]+"/", out.KeyPrefix)
	assert.Equal(t, "https://acme-pkg.s3."+awsmarketplace.Region+".amazonaws.com/"+out.KeyPrefix+RootTemplateKey, out.TemplateURL)
	assert.Empty(t, out.ChangeSetID)
	assert.Equal(t, []string{"pkg/", out.KeyPrefix}, f.prefixes)
	assert.Equal(t, []string{out.KeyPrefix + RootTemplateKey, out.KeyPrefix + "vpc.yaml", latestPackageKey}, f.bucket.puts)

	latest, err := ReadLatestPackage(context.Background(), f.bucket)
	require.NoError(t, err)
	assert.Equal(t, &LatestPackage{Hash: out.Hash, AppConfigID: stageMP.AppConfigID, TemplateURL: out.TemplateURL}, latest)
}

func TestStageSkipsUnchangedPackage(t *testing.T) {
	f := newStageFixture()
	first, err := Stage(context.Background(), f.deps, stageMP, StageRequest{})
	require.NoError(t, err)
	f.bucket.puts = nil

	again, err := Stage(context.Background(), f.deps, stageMP, StageRequest{})
	require.NoError(t, err)
	assert.False(t, again.Changed)
	assert.Equal(t, first.Hash, again.Hash)
	assert.Equal(t, first.Hash, again.PreviousHash)
	assert.Empty(t, f.bucket.puts)

	forced, err := Stage(context.Background(), f.deps, stageMP, StageRequest{Force: true})
	require.NoError(t, err)
	assert.False(t, forced.Changed)
	assert.Len(t, f.bucket.puts, 3)
}

func TestStageKeepsSubmittedMarkerForSamePackage(t *testing.T) {
	f := newStageFixture()
	mp := *stageMP
	mp.SaaSProductID = "prod-acme"
	first, err := Stage(context.Background(), f.deps, &mp, StageRequest{})
	require.NoError(t, err)
	require.NoError(t, writeLatestPackage(context.Background(), f.bucket, LatestPackage{
		Hash: first.Hash, SubmittedHash: first.Hash, SubmittedProductID: "prod-acme", ChangeSetID: "cs-acme",
	}))

	out, err := Stage(context.Background(), f.deps, &mp, StageRequest{Force: true})
	require.NoError(t, err)
	assert.Equal(t, "cs-acme", out.ChangeSetID)
	latest, err := ReadLatestPackage(context.Background(), f.bucket)
	require.NoError(t, err)
	assert.Equal(t, first.Hash, latest.SubmittedHash)
	assert.Equal(t, "cs-acme", latest.ChangeSetID)

	f.template = `{"Resources":{"New":{}}}`
	changed, err := Stage(context.Background(), f.deps, &mp, StageRequest{})
	require.NoError(t, err)
	assert.True(t, changed.Changed)
	assert.Empty(t, changed.ChangeSetID)
	latest, err = ReadLatestPackage(context.Background(), f.bucket)
	require.NoError(t, err)
	assert.Empty(t, latest.SubmittedHash)
}

func TestStageErrors(t *testing.T) {
	f := newStageFixture()
	f.deps.Compile = func(context.Context, string, string) ([]PackageFile, error) {
		return nil, errors.New("nested template vpc.yaml has no URL")
	}
	_, err := Stage(context.Background(), f.deps, stageMP, StageRequest{})
	var userErr stderr.ErrUser
	require.ErrorAs(t, err, &userErr)
	assert.Equal(t, "nested template vpc.yaml has no URL", userErr.Description)

	f = newStageFixture()
	f.sellerErr = errors.New("unable to assume seller role")
	_, err = Stage(context.Background(), f.deps, stageMP, StageRequest{})
	require.EqualError(t, err, "unable to assume seller role")
	assert.False(t, errors.As(err, &userErr))
	assert.Empty(t, f.bucket.puts)
}

func TestStageKeepsAgreementCheckURL(t *testing.T) {
	f := newStageFixture()
	var compiledWith []string
	f.deps.Compile = func(_ context.Context, _, agreementCheckURL string) ([]PackageFile, error) {
		compiledWith = append(compiledWith, agreementCheckURL)
		return []PackageFile{{Key: RootTemplateKey, Data: []byte(`{"AgreementCheckURL":"` + agreementCheckURL + `"}`)}}, nil
	}
	custom := "https://agreements.example.com/check"
	first, err := Stage(context.Background(), f.deps, stageMP, StageRequest{AgreementCheckURL: custom})
	require.NoError(t, err)
	latest, err := ReadLatestPackage(context.Background(), f.bucket)
	require.NoError(t, err)
	assert.Equal(t, custom, latest.AgreementCheckURL)

	kept := f.deps
	kept.KeepAgreementCheckURL = true
	out, err := Stage(context.Background(), kept, stageMP, StageRequest{})
	require.NoError(t, err)
	assert.False(t, out.Changed)
	assert.Equal(t, first.Hash, out.Hash)

	out, err = Stage(context.Background(), f.deps, stageMP, StageRequest{})
	require.NoError(t, err)
	assert.True(t, out.Changed)
	assert.Equal(t, []string{custom, custom, custom, "", ""}, compiledWith)
}

func TestDeliveryURLs(t *testing.T) {
	plane := awsmarketplace.PlaneDeliveryURLs("https://api.acme.example.com")
	const setup, launch = "https://app.acme.example.com/setup", "https://app.acme.example.com/launch"

	assert.Equal(t, plane, DeliveryURLs(plane, &app.AppAWSMarketplaceConfig{}))
	assert.Equal(t, awsmarketplace.DeliveryURLs{FulfillmentURL: setup, LaunchURL: plane.LaunchURL}, DeliveryURLs(plane, &app.AppAWSMarketplaceConfig{FulfillmentURL: setup}))
	assert.Equal(t, awsmarketplace.DeliveryURLs{FulfillmentURL: plane.FulfillmentURL, LaunchURL: launch}, DeliveryURLs(plane, &app.AppAWSMarketplaceConfig{LaunchURL: launch}))
	assert.Equal(t, awsmarketplace.DeliveryURLs{FulfillmentURL: setup, LaunchURL: launch}, DeliveryURLs(plane, &app.AppAWSMarketplaceConfig{FulfillmentURL: setup, LaunchURL: launch}))
}

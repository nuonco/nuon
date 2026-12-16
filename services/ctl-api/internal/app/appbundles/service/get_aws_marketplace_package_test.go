package service

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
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

func TestMarketplacePackageFilesShipCheckedTemplates(t *testing.T) {
	s := &service{}
	checked := []byte("Resources:\n  B:\n    Type: AWS::S3::Bucket\n")
	files, err := s.marketplacePackageFiles(context.Background(), []byte("{}"), []marketplaceNestedTemplate{
		{key: "custom-db.yaml", source: "https://example.com/db.yaml", custom: true, data: checked},
	})
	require.NoError(t, err)
	require.Len(t, files, 2)
	require.Equal(t, marketplaceRootTemplateKey, files[0].key)
	require.Equal(t, "custom-db.yaml", files[1].key)
	require.Equal(t, checked, files[1].data)

	_, err = s.marketplacePackageFiles(context.Background(), []byte("{}"), []marketplaceNestedTemplate{
		{key: "custom-db.yaml", source: "https://example.com/db.yaml", custom: true},
	})
	require.ErrorContains(t, err, "was not checked")
}

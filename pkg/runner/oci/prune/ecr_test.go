package prune

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseECRRepository(t *testing.T) {
	tests := map[string]struct {
		repository string
		want       ECRRepositoryRef
		wantErr    bool
	}{
		"standard": {
			repository: "123456789012.dkr.ecr.us-west-2.amazonaws.com/inl123",
			want:       ECRRepositoryRef{URL: "123456789012.dkr.ecr.us-west-2.amazonaws.com/inl123", RegistryID: "123456789012", Region: "us-west-2", Name: "inl123"},
		},
		"https scheme": {
			repository: "https://123456789012.dkr.ecr.eu-central-1.amazonaws.com/inl123",
			want:       ECRRepositoryRef{URL: "123456789012.dkr.ecr.eu-central-1.amazonaws.com/inl123", RegistryID: "123456789012", Region: "eu-central-1", Name: "inl123"},
		},
		"fips host": {
			repository: "123456789012.dkr.ecr-fips.us-east-1.amazonaws.com/inl123",
			want:       ECRRepositoryRef{URL: "123456789012.dkr.ecr-fips.us-east-1.amazonaws.com/inl123", RegistryID: "123456789012", Region: "us-east-1", Name: "inl123"},
		},
		"missing name": {repository: "123456789012.dkr.ecr.us-east-1.amazonaws.com", wantErr: true},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			got, err := ParseECRRepository(tc.repository)
			if tc.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.want, *got)
		})
	}
}

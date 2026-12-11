package managedregistry

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/nuonco/nuon/pkg/plugins/configs"
)

func TestNeedsCredential(t *testing.T) {
	cases := []struct {
		name string
		cfg  *configs.OCIRegistryRepository
		want bool
	}{
		{name: "nil", cfg: nil, want: false},
		{name: "unmanaged", cfg: &configs.OCIRegistryRepository{}, want: false},
		{
			name: "managed without a password",
			cfg:  &configs.OCIRegistryRepository{ManagedCredential: true},
			want: true,
		},
		{
			name: "managed with an empty password",
			cfg: &configs.OCIRegistryRepository{
				ManagedCredential: true,
				OCIAuth:           &configs.OCIRegistryAuth{},
			},
			want: true,
		},
		{
			name: "managed with a password already in the plan",
			cfg: &configs.OCIRegistryRepository{
				ManagedCredential: true,
				OCIAuth:           &configs.OCIRegistryAuth{Password: "token"},
			},
			want: false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, needsCredential(tc.cfg))
		})
	}
}

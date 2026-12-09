package helpers

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
)

func TestToDomainState(t *testing.T) {
	cases := map[string]struct {
		outputs  map[string]any
		public   string
		internal string
	}{
		"flat keys": {
			outputs:  map[string]any{"public_domain": "api.example.com", "internal_domain": "internal.example.com"},
			public:   "api.example.com",
			internal: "internal.example.com",
		},
		"nested nuon_dns outputs": {
			outputs: map[string]any{
				"nuon_dns": map[string]any{
					"public_domain":   map[string]any{"name": "api.example.com", "zone_id": "Z1"},
					"internal_domain": map[string]any{"name": "internal.example.com", "zone_id": "Z2"},
				},
			},
			public:   "api.example.com",
			internal: "internal.example.com",
		},
		"no domain outputs": {
			outputs: map[string]any{"nuon_dns": map[string]any{"enabled": true}},
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			st := ToDomainState(&app.InstallSandboxRun{Outputs: tc.outputs})
			require.True(t, st.Populated)
			require.Equal(t, tc.public, st.PublicDomain)
			require.Equal(t, tc.internal, st.InternalDomain)
		})
	}
}

func TestToDomainStateNilRun(t *testing.T) {
	require.False(t, ToDomainState(nil).Populated)
}

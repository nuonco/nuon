package activities

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/nuonco/nuon/services/ctl-api/internal"
)

func TestPlanEmbedsCredential(t *testing.T) {
	cases := []struct {
		name string
		cfg  *internal.Config
		want bool
	}{
		{name: "nil config", cfg: nil, want: false},
		{name: "gcp default", cfg: &internal.Config{CloudProvider: "gcp", RunnerPlanRegistryCredentials: true}, want: false},
		{name: "gcp flag off", cfg: &internal.Config{CloudProvider: "gcp", RunnerPlanRegistryCredentials: false}, want: false},
		{name: "aws default", cfg: &internal.Config{CloudProvider: "aws", RunnerPlanRegistryCredentials: true}, want: true},
		{name: "aws flag off", cfg: &internal.Config{CloudProvider: "aws", RunnerPlanRegistryCredentials: false}, want: false},
		{name: "azure default", cfg: &internal.Config{CloudProvider: "azure", RunnerPlanRegistryCredentials: true}, want: true},
		{name: "azure flag off", cfg: &internal.Config{CloudProvider: "azure", RunnerPlanRegistryCredentials: false}, want: false},
		{name: "unset provider is aws", cfg: &internal.Config{RunnerPlanRegistryCredentials: true}, want: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, planEmbedsCredential(tc.cfg))
		})
	}
}

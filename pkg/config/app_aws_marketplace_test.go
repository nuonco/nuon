package config

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAWSMarketplaceConfigGracePeriod(t *testing.T) {
	for _, valid := range []string{"", "1m", "90m", "168h"} {
		require.NoError(t, (&AWSMarketplaceConfig{GracePeriod: valid}).Validate(), valid)
	}
	for _, invalid := range []string{"7d", "30s", "soon", "-1h"} {
		require.Error(t, (&AWSMarketplaceConfig{GracePeriod: invalid}).Validate(), invalid)
	}
}

func TestAWSMarketplaceConfigListingBranch(t *testing.T) {
	for _, valid := range []string{"", "main", "release/2026", "my branch"} {
		require.NoError(t, (&AWSMarketplaceConfig{ListingBranch: valid}).Validate(), valid)
	}
	for _, invalid := range []string{" main", "main ", "\tmain\n", " "} {
		require.Error(t, (&AWSMarketplaceConfig{ListingBranch: invalid}).Validate(), invalid)
	}
}

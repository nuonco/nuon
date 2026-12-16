package build

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nuonco/nuon/pkg/config"
)

func TestAWSMarketplaceConfigListingBranch(t *testing.T) {
	obj, err := AWSMarketplaceConfig(&config.AWSMarketplaceConfig{ListingBranch: "main"}, "app-acme", "cfg-acme")
	require.NoError(t, err)
	assert.Equal(t, "main", obj.ListingBranch)

	_, err = AWSMarketplaceConfig(&config.AWSMarketplaceConfig{ListingBranch: " main"}, "app-acme", "cfg-acme")
	require.Error(t, err)
}

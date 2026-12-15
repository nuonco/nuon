package awsmarketplace

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nuonco/nuon/pkg/config/sync"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
)

func TestMergeManagedListing(t *testing.T) {
	listing := &app.AppAWSMarketplaceListing{SaaSProductID: "prod-acme", QuickLaunchDeliveryOptionID: "do-ql"}

	t.Run("fills product and delivery option", func(t *testing.T) {
		obj := &app.AppAWSMarketplaceConfig{}
		require.NoError(t, mergeManagedListing(obj, listing))
		assert.Equal(t, "prod-acme", obj.SaaSProductID)
		assert.Equal(t, "do-ql", obj.DeliveryOptionID)
	})

	t.Run("keeps an explicit delivery option", func(t *testing.T) {
		obj := &app.AppAWSMarketplaceConfig{SaaSProductID: "prod-acme", DeliveryOptionID: "do-other"}
		require.NoError(t, mergeManagedListing(obj, listing))
		assert.Equal(t, "do-other", obj.DeliveryOptionID)
	})

	t.Run("listing still being created", func(t *testing.T) {
		obj := &app.AppAWSMarketplaceConfig{}
		require.NoError(t, mergeManagedListing(obj, &app.AppAWSMarketplaceListing{Status: app.AWSMarketplaceListingStatusCreating}))
		assert.Empty(t, obj.SaaSProductID)
	})

	t.Run("mismatched product", func(t *testing.T) {
		obj := &app.AppAWSMarketplaceConfig{SaaSProductID: "prod-other"}
		err := mergeManagedListing(obj, listing)
		var syncErr sync.SyncErr
		require.ErrorAs(t, err, &syncErr)
		assert.Contains(t, syncErr.Description, "prod-acme")
		assert.Equal(t, "prod-other", obj.SaaSProductID)
	})
}

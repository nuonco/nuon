package helpers

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
)

func TestMarketplaceRunnerImageRequiresOrgAndApp(t *testing.T) {
	h := &Helpers{}

	for _, ids := range [][2]string{{"", "app123"}, {"org123", ""}, {"", ""}} {
		img, err := h.LatestMarketplaceRunnerImage(context.Background(), ids[0], ids[1])
		require.Error(t, err)
		require.Nil(t, img)

		n, err := h.PointMarketplaceRunners(context.Background(), &app.AppAWSMarketplaceRunnerImage{OrgID: ids[0], AppID: ids[1]})
		require.Error(t, err)
		require.Zero(t, n)
	}
}

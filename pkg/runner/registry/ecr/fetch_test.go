package ecr

import (
	"testing"

	"github.com/stretchr/testify/require"

	ecrauthorization "github.com/nuonco/nuon/pkg/aws/ecr-authorization"
	"github.com/nuonco/nuon/pkg/oci/marketplacecopy"
	"github.com/nuonco/nuon/pkg/plugins/configs"
)

func TestMarketplaceAccessInfo(t *testing.T) {
	const buyer = "123456789012.dkr.ecr.us-east-1.amazonaws.com"
	auth := &ecrauthorization.Authorization{ServerAddress: "https://" + buyer}
	for _, host := range []string{buyer, marketplacecopy.Registry, marketplacecopy.Registry + ".example.com"} {
		cfg := &configs.OCIRegistryRepository{Repository: host + "/acme/api", LoginServer: host}
		info, err := accessInfo(cfg, auth)
		require.NoError(t, err)
		if host == buyer || host == marketplacecopy.Registry {
			require.Equal(t, cfg.Repository, info.RepositoryURI())
			require.Equal(t, "https://"+host, info.Auth.ServerAddress)
		} else {
			require.Equal(t, "https://"+buyer, info.Auth.ServerAddress)
		}
	}
}

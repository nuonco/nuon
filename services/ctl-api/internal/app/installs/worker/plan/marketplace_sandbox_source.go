package plan

import (
	"github.com/pkg/errors"

	plantypes "github.com/nuonco/nuon/pkg/plans/types"
	"github.com/nuonco/nuon/pkg/plugins/configs"
	"github.com/nuonco/nuon/pkg/types/state"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
)

func marketplaceSandboxSource(source state.OCIArtifactOutputs) *plantypes.OCISource {
	return &plantypes.OCISource{
		Registry: &configs.OCIRegistryRepository{
			Plugin: "oci", RegistryType: configs.OCIRegistryTypeECR,
			Repository: source.Repository, LoginServer: app.AWSMarketplaceECRDomain, Region: app.AWSMarketplaceECRRegion,
		},
		Tag: source.Digest,
	}
}

func authorizeMarketplaceSource(source *plantypes.OCISource, cloudAuth *CloudAuth) error {
	if source == nil || source.Registry == nil || source.Registry.LoginServer != app.AWSMarketplaceECRDomain {
		return nil
	}
	if cloudAuth == nil || cloudAuth.AWS == nil {
		return errors.New("AWS Marketplace sandbox source requires an AWS role")
	}
	auth := *cloudAuth.AWS
	auth.Region = app.AWSMarketplaceECRRegion
	source.Registry.ECRAuth = &auth
	return nil
}

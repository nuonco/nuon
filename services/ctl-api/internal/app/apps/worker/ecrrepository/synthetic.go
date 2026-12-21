package ecrrepository

import (
	"fmt"

	"github.com/nuonco/nuon/services/ctl-api/internal"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
)

// BuildGARResponse synthesizes a ProvisionECRRepositoryResponse for a GCP-hosted
// control plane. GCP Artifact Registry Docker repositories accept arbitrary path
// hierarchies, so apps share the management repository with org/app as a path
// prefix rather than getting their own GCP-side repo.
func BuildGARResponse(repositoryURL, orgID, appID, region string) *ProvisionECRRepositoryResponse {
	return &ProvisionECRRepositoryResponse{
		RepositoryName: fmt.Sprintf("%s/%s", orgID, appID),
		RepositoryURI:  fmt.Sprintf("%s/%s/%s", repositoryURL, orgID, appID),
		Region:         region,
	}
}

// BuildACRResponse synthesizes a ProvisionECRRepositoryResponse for an
// Azure-hosted control plane. ACR uses the same shared-registry pattern as GAR.
func BuildACRResponse(registryURL, orgID, appID, region string) *ProvisionECRRepositoryResponse {
	return &ProvisionECRRepositoryResponse{
		RepositoryName: fmt.Sprintf("%s/%s", orgID, appID),
		RepositoryURI:  fmt.Sprintf("%s/%s/%s", registryURL, orgID, appID),
		Region:         region,
	}
}

func UseNuonRegistry(cfg *internal.Config, currentApp *app.App) bool {
	if currentApp.Repository.ID != "" {
		return currentApp.Repository.InNuonRegistry()
	}
	return cfg.EmbeddedRegistryEnabled
}

func BuildNuonRegistryResponse(cfg *internal.Config, orgID, appID string) (*ProvisionECRRepositoryResponse, error) {
	host, _, err := cfg.EmbeddedRegistryHost()
	if err != nil {
		return nil, err
	}
	return &ProvisionECRRepositoryResponse{
		RegistryID:     app.AppRepositoryRegistryIDNuon,
		RepositoryName: fmt.Sprintf("%s/%s", orgID, appID),
		RepositoryURI:  fmt.Sprintf("%s/%s/%s", host, orgID, appID),
		Region:         cfg.AppRegion,
	}, nil
}

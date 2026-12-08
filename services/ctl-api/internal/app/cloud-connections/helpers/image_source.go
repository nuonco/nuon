package helpers

import (
	"context"
	"fmt"
	"strings"

	"github.com/distribution/reference"
	"golang.org/x/oauth2"

	ecrauth "github.com/nuonco/nuon/pkg/aws/ecr-authorization"
	"github.com/nuonco/nuon/pkg/azure/acr"
	"github.com/nuonco/nuon/pkg/oci/metadata"
	"github.com/nuonco/nuon/pkg/plugins/configs"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	cloudconnections "github.com/nuonco/nuon/services/ctl-api/internal/app/cloud-connections"
)

func (h *Helpers) ExternalImageSourceRepository(cfg *app.ExternalImageComponentConfig) (*configs.OCIRegistryRepository, error) {
	switch {
	case cfg.AWSECRImageConfig != nil:
		return &configs.OCIRegistryRepository{
			RegistryType: configs.OCIRegistryTypeECR,
			Repository:   cfg.ImageURL,
			Region:       cfg.AWSECRImageConfig.AWSRegion,
		}, nil
	case cfg.GCPGARImageConfig != nil:
		return &configs.OCIRegistryRepository{
			RegistryType:             configs.OCIRegistryTypeGAR,
			Repository:               cfg.ImageURL,
			Region:                   cfg.GCPGARImageConfig.GCPRegion,
			LoginServer:              fmt.Sprintf("%s-docker.pkg.dev", cfg.GCPGARImageConfig.GCPRegion),
			ServiceAccountEmail:      cfg.GCPGARImageConfig.ServiceAccountEmail,
			WorkloadIdentityProvider: cfg.GCPGARImageConfig.WorkloadIdentityProvider,
		}, nil
	case cfg.AzureACRImageConfig != nil:
		if err := acr.ValidateLoginServer(cfg.AzureACRImageConfig.RegistryURL, h.cfg.ManagementACRRegistryURL); err != nil {
			return nil, err
		}
		if err := acr.ValidateImageHost(cfg.AzureACRImageConfig.RegistryURL, cfg.ImageURL); err != nil {
			return nil, err
		}
		return &configs.OCIRegistryRepository{
			RegistryType: configs.OCIRegistryTypeACR,
			Repository:   cfg.ImageURL,
			LoginServer:  cfg.AzureACRImageConfig.RegistryURL,
		}, nil
	}

	ref, err := reference.ParseAnyReference(cfg.ImageURL)
	if err != nil {
		return nil, fmt.Errorf("invalid image reference %q: %w", cfg.ImageURL, err)
	}
	named, err := reference.ParseDockerRef(ref.String())
	if err != nil {
		return nil, fmt.Errorf("unable to parse docker ref: %w", err)
	}
	loginServer := reference.Domain(named)
	if loginServer != "docker.io" {
		loginServer = ""
	}
	return &configs.OCIRegistryRepository{
		RegistryType: configs.OCIRegistryTypePublicOCI,
		Repository:   cfg.ImageURL,
		LoginServer:  loginServer,
		OCIAuth:      &configs.OCIRegistryAuth{},
	}, nil
}

func AuthorizeExternalImageSource(ctx context.Context, authorizer cloudconnections.ImageAuthorizer, source *configs.OCIRegistryRepository, orgID string, cfg *app.ExternalImageComponentConfig) (bool, error) {
	switch {
	case cfg.AWSECRImageConfig != nil:
		auth, err := authorizer.ECRAuthorization(ctx, orgID, cfg.AWSECRImageConfig, cfg.ImageURL)
		if err != nil {
			return false, fmt.Errorf("authorize ECR source: %w", err)
		}
		return true, applyECRAuthorization(source, auth)
	case cfg.GCPGARImageConfig != nil:
		token, err := authorizer.GARAuthorization(ctx, orgID, cfg.GCPGARImageConfig, cfg.ImageURL)
		if err != nil {
			return false, fmt.Errorf("authorize GAR source: %w", err)
		}
		return true, applyGARAuthorization(source, token, cfg.GCPGARImageConfig.GCPRegion, cfg.ImageURL)
	case cfg.AzureACRImageConfig != nil:
		auth, err := authorizer.ACRAuthorization(ctx, orgID, cfg.AzureACRImageConfig, cfg.ImageURL)
		if err != nil {
			return false, fmt.Errorf("authorize ACR source: %w", err)
		}
		if auth == nil {
			return false, nil
		}
		return true, applyACRAuthorization(source, auth, cfg.AzureACRImageConfig.RegistryURL, cfg.ImageURL)
	}
	return true, nil
}

func applyECRAuthorization(source *configs.OCIRegistryRepository, auth *ecrauth.Authorization) error {
	repo, err := ecrauth.TrimRepositoryName(source.Repository, auth.ServerAddress)
	if err != nil {
		return fmt.Errorf("invalid ECR source repository: %w", err)
	}
	source.RegistryType = configs.OCIRegistryTypePrivateOCI
	source.Repository = repo
	source.LoginServer = strings.TrimPrefix(auth.ServerAddress, "https://")
	source.ECRAuth = nil
	source.OCIAuth = &configs.OCIRegistryAuth{Username: auth.Username, Password: auth.RegistryToken}
	return nil
}

func applyGARAuthorization(source *configs.OCIRegistryRepository, token *oauth2.Token, cfgRegion, imageURL string) error {
	source.RegistryType = configs.OCIRegistryTypePrivateOCI
	source.LoginServer = cfgRegion + "-docker.pkg.dev"
	source.Repository = strings.TrimPrefix(imageURL, source.LoginServer+"/")
	source.ServiceAccountEmail = ""
	source.WorkloadIdentityProvider = ""
	source.OCIAuth = &configs.OCIRegistryAuth{Username: "oauth2accesstoken", Password: token.AccessToken}
	return nil
}

func applyACRAuthorization(source *configs.OCIRegistryRepository, auth *metadata.RegistryAuth, cfgRegistryURL, imageURL string) error {
	source.RegistryType = configs.OCIRegistryTypePrivateOCI
	_, repository, _ := strings.Cut(imageURL, "/")
	source.LoginServer = strings.ToLower(cfgRegistryURL)
	source.Repository = repository
	source.ACRAuth = nil
	source.ACRAppRegistration = nil
	source.OCIAuth = &configs.OCIRegistryAuth{Username: auth.Username, Password: auth.Password}
	return nil
}

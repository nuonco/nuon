package ecr

import (
	"context"
	"fmt"
	"strings"

	"github.com/go-playground/validator/v10"

	ecrauthorization "github.com/nuonco/nuon/pkg/aws/ecr-authorization"
	"github.com/nuonco/nuon/pkg/oci/marketplacecopy"
	"github.com/nuonco/nuon/pkg/plugins/configs"
	"github.com/nuonco/nuon/pkg/runner/registry"
)

func FetchAccessInfo(ctx context.Context, cfg *configs.OCIRegistryRepository) (*registry.AccessInfo, error) {
	authProvider, err := ecrauthorization.New(validator.New(),
		ecrauthorization.WithCredentials(cfg.ECRAuth),
	)
	if err != nil {
		return nil, fmt.Errorf("unable to get auth provider: %w", err)
	}

	authorization, err := authProvider.GetAuthorization(ctx)
	if err != nil {
		return nil, fmt.Errorf("unable to get authorization: %w", err)
	}

	return accessInfo(cfg, authorization)
}

func accessInfo(cfg *configs.OCIRegistryRepository, authorization *ecrauthorization.Authorization) (*registry.AccessInfo, error) {
	server := authorization.ServerAddress
	// ECR returns the caller's registry even for cross-account pulls. Never send
	// its token to an arbitrary login server supplied by the plan.
	if cfg.LoginServer == marketplacecopy.Registry && strings.HasPrefix(cfg.Repository, marketplacecopy.Registry+"/") {
		server = "https://" + marketplacecopy.Registry
	}
	repoName, err := ecrauthorization.TrimRepositoryName(cfg.Repository, server)
	if err != nil {
		return nil, fmt.Errorf("unable to trim repository name: %w", err)
	}

	// return the registry
	return &registry.AccessInfo{
		Image: repoName,
		Auth: &registry.AccessInfoAuth{
			Username:      authorization.Username,
			Password:      authorization.RegistryToken,
			ServerAddress: server,
		},
	}, nil
}

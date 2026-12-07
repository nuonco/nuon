package ociprune

import (
	"context"
	"fmt"

	"github.com/nuonco/nuon/pkg/kube"
	"github.com/nuonco/nuon/pkg/plugins/configs"
	"github.com/nuonco/nuon/pkg/runner/oci/prune"
)

type registry interface {
	RepositoryURL() string
	ListManifests(ctx context.Context) ([]prune.Manifest, error)
	Delete(ctx context.Context, deletions []prune.Deletion) ([]string, []prune.DeleteFailure, error)
}

type (
	openRegistryFn func(ctx context.Context, cfg *configs.OCIRegistryRepository) (registry, error)
	scanClusterFn  func(ctx context.Context, ci *kube.ClusterInfo, repositoryURLs []string) (map[string]*prune.InUse, error)
)

func openRegistry(ctx context.Context, cfg *configs.OCIRegistryRepository) (registry, error) {
	switch cfg.RegistryType {
	case configs.OCIRegistryTypeECR:
		return prune.NewECRRepository(ctx, cfg)
	case configs.OCIRegistryTypeGAR:
		return prune.NewGARRepository(ctx, cfg)
	case configs.OCIRegistryTypeACR:
		return prune.NewACRRepository(ctx, cfg)
	default:
		return nil, fmt.Errorf("registry pruning does not support registry type %q", cfg.RegistryType)
	}
}

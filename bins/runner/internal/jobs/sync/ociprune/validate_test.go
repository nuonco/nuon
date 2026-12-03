package ociprune

import (
	"testing"

	"github.com/go-playground/validator/v10"
	"github.com/stretchr/testify/assert"

	"github.com/nuonco/nuon/pkg/kube"
	plantypes "github.com/nuonco/nuon/pkg/plans/types"
	"github.com/nuonco/nuon/pkg/plugins/configs"
)

func TestPlanValidation(t *testing.T) {
	v := validator.New()
	repo := &configs.OCIRegistryRepository{RegistryType: configs.OCIRegistryTypeGAR, Repository: "us-docker.pkg.dev/p/inst/api"}

	assert.NoError(t, v.Struct(&plantypes.PruneOCIPlan{
		Repositories: []plantypes.PruneOCIRepository{{Registry: repo, OwnedTags: []string{"1.0"}}},
		MaxDeletes:   200,
		ClusterInfo:  &kube.ClusterInfo{},
	}), "repositories without a top-level registry")

	assert.NoError(t, v.Struct(&plantypes.PruneOCIPlan{
		Registry:    repo,
		MaxDeletes:  200,
		ClusterInfo: &kube.ClusterInfo{},
	}), "single registry")

	assert.Error(t, v.Struct(&plantypes.PruneOCIPlan{
		MaxDeletes:  200,
		ClusterInfo: &kube.ClusterInfo{},
	}), "no registry at all")

	assert.Error(t, v.Struct(&plantypes.PruneOCIPlan{
		Repositories: []plantypes.PruneOCIRepository{{OwnedTags: []string{"1.0"}}},
		MaxDeletes:   200,
		ClusterInfo:  &kube.ClusterInfo{},
	}), "repository entry without a registry")
}

package plan

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/nuonco/nuon/pkg/plugins/configs"
)

func TestRepositoryNamedAfterInstall(t *testing.T) {
	tests := map[string]struct {
		repository, installID string
		want                  bool
	}{
		"install repo":            {"123456789012.dkr.ecr.us-east-1.amazonaws.com/inl123", "inl123", true},
		"install repo with https": {"https://123456789012.dkr.ecr.us-east-1.amazonaws.com/inl123", "inl123", true},
		"shared repo":             {"123456789012.dkr.ecr.us-east-1.amazonaws.com/shared", "inl123", false},
		"nested path":             {"123456789012.dkr.ecr.us-east-1.amazonaws.com/team/inl123", "inl123", false},
		"no repository name":      {"123456789012.dkr.ecr.us-east-1.amazonaws.com", "inl123", false},
		"empty install id":        {"123456789012.dkr.ecr.us-east-1.amazonaws.com/", "", false},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, tc.want, repositoryNamedAfterInstall(tc.repository, tc.installID))
		})
	}
}

func TestRegistryNamedAfterInstall(t *testing.T) {
	gar := configs.OCIRegistryTypeGAR
	acr := configs.OCIRegistryTypeACR
	tests := map[string]struct {
		registryType configs.OCIRegistryType
		repository   string
		installID    string
		want         bool
	}{
		"gar repo is install id":      {gar, "us-central1-docker.pkg.dev/proj/inl123/api", "inl123", true},
		"gar repo prefixed":           {gar, "us-central1-docker.pkg.dev/proj/n-inl123/api", "inl123", true},
		"gar shared repo":             {gar, "us-central1-docker.pkg.dev/proj/shared/api", "inl123", false},
		"gar install id only in path": {gar, "us-central1-docker.pkg.dev/inl123/shared/api", "inl123", false},
		"acr registry is install id":  {acr, "inl123/api", "inl123", true},
		"acr registry suffixed":       {acr, "inl123acr/api", "inl123", true},
		"acr shared registry":         {acr, "shared/inl123", "inl123", false},
		"ecr is not handled here":     {configs.OCIRegistryTypeECR, "123.dkr.ecr.us-east-1.amazonaws.com/inl123", "inl123", false},
		"empty install id":            {gar, "us-central1-docker.pkg.dev/proj/inl123/api", "", false},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			cfg := &configs.OCIRegistryRepository{RegistryType: tc.registryType, Repository: tc.repository}
			assert.Equal(t, tc.want, registryNamedAfterInstall(cfg, tc.installID))
		})
	}
}

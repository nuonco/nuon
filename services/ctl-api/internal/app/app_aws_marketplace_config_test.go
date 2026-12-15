package app

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nuonco/nuon/pkg/labels"
)

func TestResolveMarketplaceOCIOutputs(t *testing.T) {
	mpInstall := &Install{
		Labeled: labels.Labeled{
			Labels: labels.Labels{
				InstallLabelAWSMarketplace: "true",
			},
		},
	}
	nonMPInstall := &Install{
		Labeled: labels.Labeled{
			Labels: labels.Labels{
				"env": "prod",
			},
		},
	}

	t.Run("resolves explicit marketplace repository and digest", func(t *testing.T) {
		build := &ComponentBuild{
			ResolvedTag:           "main-0123456789abcdef0123456789abcdef01234567",
			SourceDigest:          "sha256:1111111111111111111111111111111111111111111111111111111111111111",
			MarketplaceRepository: "709825985650.dkr.ecr.us-east-1.amazonaws.com/acme/enterprise/orchestrator",
			MarketplaceDigest:     "sha256:2222222222222222222222222222222222222222222222222222222222222222",
		}
		out, ok := ResolveMarketplaceOCIOutputs(nil, mpInstall, build, "orchestrator_img")
		require.True(t, ok)
		assert.Equal(t, "709825985650.dkr.ecr.us-east-1.amazonaws.com/acme/enterprise/orchestrator", out.Repository)
		assert.Equal(t, "main-0123456789abcdef0123456789abcdef01234567@sha256:2222222222222222222222222222222222222222222222222222222222222222", out.Tag)
		assert.Equal(t, "709825985650.dkr.ecr.us-east-1.amazonaws.com/acme/enterprise/orchestrator@sha256:2222222222222222222222222222222222222222222222222222222222222222", out.Ref)
		assert.Equal(t, "sha256:2222222222222222222222222222222222222222222222222222222222222222", out.Digest)
	})

	t.Run("derives repository from DirectECRPull prefix and source digest", func(t *testing.T) {
		mpCfg := &AppAWSMarketplaceConfig{
			RepositoryPrefix: "acme/rehearsal",
			DirectECRPull:    true,
		}
		build := &ComponentBuild{
			ResolvedTag:  "v1.4.2",
			SourceDigest: "sha256:3333333333333333333333333333333333333333333333333333333333333333",
		}
		out, ok := ResolveMarketplaceOCIOutputs(mpCfg, mpInstall, build, "byoc_ai_gateway")
		require.True(t, ok)
		assert.Equal(t, "709825985650.dkr.ecr.us-east-1.amazonaws.com/acme/rehearsal/byoc_ai_gateway", out.Repository)
		assert.Equal(t, "v1.4.2@sha256:3333333333333333333333333333333333333333333333333333333333333333", out.Tag)
		assert.Equal(t, "709825985650.dkr.ecr.us-east-1.amazonaws.com/acme/rehearsal/byoc_ai_gateway@sha256:3333333333333333333333333333333333333333333333333333333333333333", out.Ref)
	})

	t.Run("skips non-marketplace installs", func(t *testing.T) {
		mpCfg := &AppAWSMarketplaceConfig{
			RepositoryPrefix: "acme/rehearsal",
			DirectECRPull:    true,
		}
		build := &ComponentBuild{
			SourceDigest: "sha256:3333333333333333333333333333333333333333333333333333333333333333",
		}
		_, ok := ResolveMarketplaceOCIOutputs(mpCfg, nonMPInstall, build, "orchestrator")
		assert.False(t, ok)
	})
}

func TestAWSMarketplaceGracePeriodDuration(t *testing.T) {
	var unset *AppAWSMarketplaceConfig
	assert.Equal(t, DefaultAWSMarketplaceGracePeriod, unset.GracePeriodDuration())
	assert.Equal(t, DefaultAWSMarketplaceGracePeriod, (&AppAWSMarketplaceConfig{}).GracePeriodDuration())
	assert.Equal(t, 90*time.Minute, (&AppAWSMarketplaceConfig{GracePeriod: "90m"}).GracePeriodDuration())
	assert.Equal(t, DefaultAWSMarketplaceGracePeriod, (&AppAWSMarketplaceConfig{GracePeriod: "10s"}).GracePeriodDuration())
	assert.Equal(t, DefaultAWSMarketplaceGracePeriod, (&AppAWSMarketplaceConfig{GracePeriod: "7d"}).GracePeriodDuration())
}

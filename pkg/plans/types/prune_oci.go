package plantypes

import (
	"github.com/nuonco/nuon/pkg/kube"
	"github.com/nuonco/nuon/pkg/plugins/configs"
)

type PruneOCIPlan struct {
	Registry  *configs.OCIRegistryRepository `json:"registry" validate:"required_without=Repositories"`
	OwnedTags []string                       `json:"owned_tags"`
	KeepTags  []string                       `json:"keep_tags"`

	Repositories []PruneOCIRepository `json:"repositories,omitempty" validate:"dive"`

	DryRun             bool  `json:"dry_run"`
	GracePeriodSeconds int64 `json:"grace_period_seconds" validate:"gte=0"`
	MaxDeletes         int   `json:"max_deletes" validate:"gt=0"`

	ClusterInfo *kube.ClusterInfo `json:"cluster_info,block" validate:"required"`

	MinSandboxMode
}

type PruneOCIRepository struct {
	Registry  *configs.OCIRegistryRepository `json:"registry" validate:"required"`
	OwnedTags []string                       `json:"owned_tags"`
	KeepTags  []string                       `json:"keep_tags"`
}

// Targets returns the repositories to prune: Repositories when set, otherwise
// the single Registry with the top-level tag sets.
func (p *PruneOCIPlan) Targets() []PruneOCIRepository {
	if len(p.Repositories) > 0 {
		return p.Repositories
	}
	return []PruneOCIRepository{{Registry: p.Registry, OwnedTags: p.OwnedTags, KeepTags: p.KeepTags}}
}

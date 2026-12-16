package orgregistry

import (
	"testing"

	plantypes "github.com/nuonco/nuon/pkg/plans/types"
	"github.com/nuonco/nuon/pkg/plugins/configs"
)

func TestManagedRegistries(t *testing.T) {
	managed := func() *configs.OCIRegistryRepository {
		return &configs.OCIRegistryRepository{Repository: "acme/app", ManagedCredential: true}
	}

	tests := []struct {
		name      string
		plan      *plantypes.CompositePlan
		wantCount int
		wantPush  bool
	}{
		{
			name:      "deploy source is pull only",
			plan:      &plantypes.CompositePlan{DeployPlan: &plantypes.DeployPlan{Src: managed()}},
			wantCount: 1,
		},
		{
			name:      "deploy source from the install registry needs no credential",
			plan:      &plantypes.CompositePlan{DeployPlan: &plantypes.DeployPlan{Src: &configs.OCIRegistryRepository{Repository: "acme/app"}}},
			wantCount: 0,
		},
		{
			name:      "sync source is pull only",
			plan:      &plantypes.CompositePlan{SyncOCIPlan: &plantypes.SyncOCIPlan{Src: managed(), Dst: &configs.OCIRegistryRepository{}}},
			wantCount: 1,
		},
		{
			name:      "build destination pushes",
			plan:      &plantypes.CompositePlan{BuildPlan: &plantypes.BuildPlan{Dst: managed()}},
			wantCount: 1,
			wantPush:  true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, push := ManagedRegistries(tt.plan)
			if len(got) != tt.wantCount {
				t.Fatalf("registries = %d, want %d", len(got), tt.wantCount)
			}
			if push != tt.wantPush {
				t.Fatalf("push = %v, want %v", push, tt.wantPush)
			}
		})
	}
}

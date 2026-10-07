package state

import (
	"testing"

	"github.com/stretchr/testify/assert"

	installactivities "github.com/nuonco/nuon/services/ctl-api/internal/app/installs/worker/activities"
	state "github.com/nuonco/nuon/services/ctl-api/internal/pkg/state"
)

func TestPlanPartialRefreshes(t *testing.T) {
	tests := map[string]struct {
		targets []state.PartialTarget
		want    map[state.PartialName][]string
	}{
		"no targets": {
			targets: nil,
			want:    map[state.PartialName][]string{},
		},
		"untargeted partials refresh fully": {
			targets: []state.PartialTarget{{Name: state.PartialSandbox}, {Name: state.PartialComponents}},
			want: map[state.PartialName][]string{
				state.PartialSandbox:    nil,
				state.PartialComponents: nil,
			},
		},
		"component and action entities are targeted and deduplicated": {
			targets: []state.PartialTarget{
				{Name: state.PartialComponents, EntityID: "inc-1"},
				{Name: state.PartialComponents, EntityID: "inc-2"},
				{Name: state.PartialComponents, EntityID: "inc-1"},
				{Name: state.PartialActions, EntityID: "iaw-1"},
			},
			want: map[state.PartialName][]string{
				state.PartialComponents: {"inc-1", "inc-2"},
				state.PartialActions:    {"iaw-1"},
			},
		},
		"untargeted entry widens a targeted partial to a full refresh": {
			targets: []state.PartialTarget{
				{Name: state.PartialComponents, EntityID: "inc-1"},
				{Name: state.PartialComponents},
				{Name: state.PartialComponents, EntityID: "inc-2"},
			},
			want: map[state.PartialName][]string{
				state.PartialComponents: nil,
			},
		},
		"entity ids on partials without entity refresh are refreshed fully": {
			targets: state.TargetsForHint(state.HintSandboxProvisioned, "inc-1"),
			want: map[state.PartialName][]string{
				state.PartialSandbox: nil,
				state.PartialDomain:  nil,
			},
		},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, tc.want, planPartialRefreshes(tc.targets))
		})
	}
}

func TestAddToPublicationScope(t *testing.T) {
	type refresh struct {
		partial   state.PartialName
		entityIDs []string
		names     []string
	}

	tests := map[string]struct {
		refreshes []refresh
		want      installactivities.StatePublicationScope
	}{
		"full refreshes are scoped by partial": {
			refreshes: []refresh{
				{partial: state.PartialSandbox},
				{partial: state.PartialComponents},
			},
			want: installactivities.StatePublicationScope{
				Partials: []state.PartialName{state.PartialSandbox, state.PartialComponents},
			},
		},
		"targeted refreshes are scoped by entity name": {
			refreshes: []refresh{
				{partial: state.PartialActions, entityIDs: []string{"iaw-1"}, names: []string{"migrate"}},
				{partial: state.PartialComponents, entityIDs: []string{"inc-1", "inc-2"}, names: []string{"api", "db"}},
			},
			want: installactivities.StatePublicationScope{
				ComponentNames:      []string{"api", "db"},
				ActionWorkflowNames: []string{"migrate"},
			},
		},
		"mixed refreshes keep full and targeted scopes separate": {
			refreshes: []refresh{
				{partial: state.PartialStack},
				{partial: state.PartialComponents, entityIDs: []string{"inc-1"}, names: []string{"api"}},
			},
			want: installactivities.StatePublicationScope{
				Partials:       []state.PartialName{state.PartialStack},
				ComponentNames: []string{"api"},
			},
		},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			scope := &installactivities.StatePublicationScope{}
			for _, r := range tc.refreshes {
				addToPublicationScope(scope, r.partial, r.entityIDs, r.names)
			}
			assert.Equal(t, tc.want, *scope)
		})
	}
}

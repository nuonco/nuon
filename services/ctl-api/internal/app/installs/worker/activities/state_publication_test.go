package activities

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	pkgstate "github.com/nuonco/nuon/pkg/types/state"
	statepartials "github.com/nuonco/nuon/services/ctl-api/internal/pkg/state"
)

func publicationTestState(version string, components, actions []string) *pkgstate.State {
	st := &pkgstate.State{
		ID:         "inst-1",
		Name:       "acme",
		Components: make(map[string]any, len(components)),
		Actions:    pkgstate.NewActionsState(),
		Runner:     &pkgstate.RunnerState{Populated: true, ID: "runner-" + version},
		Sandbox:    &pkgstate.SandboxState{Populated: true, Status: "sandbox-" + version},
		Labels:     map[string]string{"team": version},
	}
	st.Actions.Populated = true
	for _, name := range components {
		st.Components[name] = map[string]any{"status": version}
	}
	for _, name := range actions {
		st.Actions.Workflows[name] = &pkgstate.ActionWorkflowState{Populated: true, ID: version}
	}
	return st
}

func componentVersions(st *pkgstate.State) map[string]string {
	out := make(map[string]string, len(st.Components))
	for name, raw := range st.Components {
		out[name] = raw.(map[string]any)["status"].(string)
	}
	return out
}

func actionVersions(st *pkgstate.State) map[string]string {
	out := map[string]string{}
	if st.Actions == nil {
		return out
	}
	for name, wf := range st.Actions.Workflows {
		out[name] = wf.ID
	}
	return out
}

func TestMergeStatePublication(t *testing.T) {
	tests := map[string]struct {
		latest     func() *pkgstate.State
		update     func() *pkgstate.State
		scope      *StatePublicationScope
		wantErr    string
		components map[string]string
		actions    map[string]string
		runnerID   string
		sandbox    string
		labels     map[string]string
	}{
		"legacy save without scope publishes the update verbatim": {
			latest:     func() *pkgstate.State { return publicationTestState("new", []string{"api", "db"}, []string{"migrate"}) },
			update:     func() *pkgstate.State { return publicationTestState("stale", []string{"api"}, nil) },
			components: map[string]string{"api": "stale"},
			actions:    map[string]string{},
			runnerID:   "runner-stale",
			sandbox:    "sandbox-stale",
			labels:     map[string]string{"team": "stale"},
		},
		"targeted component keeps latest siblings and ignores stale siblings in update": {
			latest: func() *pkgstate.State { return publicationTestState("new", []string{"api", "db"}, []string{"migrate"}) },
			update: func() *pkgstate.State {
				st := publicationTestState("stale", []string{"api", "db", "cache"}, []string{"migrate"})
				st.Components["api"] = map[string]any{"status": "fresh"}
				return st
			},
			scope:      &StatePublicationScope{ComponentNames: []string{"api"}},
			components: map[string]string{"api": "fresh", "db": "new"},
			actions:    map[string]string{"migrate": "new"},
			runnerID:   "runner-new",
			sandbox:    "sandbox-new",
			labels:     map[string]string{"team": "new"},
		},
		"targeted component absent from update is removed": {
			latest:     func() *pkgstate.State { return publicationTestState("new", []string{"api", "db"}, nil) },
			update:     func() *pkgstate.State { return publicationTestState("stale", []string{"db"}, nil) },
			scope:      &StatePublicationScope{ComponentNames: []string{"api"}},
			components: map[string]string{"db": "new"},
			actions:    map[string]string{},
			runnerID:   "runner-new",
			sandbox:    "sandbox-new",
			labels:     map[string]string{"team": "new"},
		},
		"targeted action keeps latest sibling workflows": {
			latest: func() *pkgstate.State {
				return publicationTestState("new", []string{"api"}, []string{"migrate", "backup"})
			},
			update: func() *pkgstate.State {
				st := publicationTestState("stale", nil, []string{"migrate", "backup"})
				st.Actions.Workflows["backup"].ID = "fresh"
				return st
			},
			scope:      &StatePublicationScope{ActionWorkflowNames: []string{"backup"}},
			components: map[string]string{"api": "new"},
			actions:    map[string]string{"migrate": "new", "backup": "fresh"},
			runnerID:   "runner-new",
			sandbox:    "sandbox-new",
			labels:     map[string]string{"team": "new"},
		},
		"targeted action creates actions state when latest has none": {
			latest: func() *pkgstate.State {
				st := publicationTestState("new", []string{"api"}, nil)
				st.Actions = nil
				return st
			},
			update:     func() *pkgstate.State { return publicationTestState("fresh", nil, []string{"migrate"}) },
			scope:      &StatePublicationScope{ActionWorkflowNames: []string{"migrate"}},
			components: map[string]string{"api": "new"},
			actions:    map[string]string{"migrate": "fresh"},
			runnerID:   "runner-new",
			sandbox:    "sandbox-new",
			labels:     map[string]string{"team": "new"},
		},
		"full components refresh replaces the partial": {
			latest:     func() *pkgstate.State { return publicationTestState("new", []string{"api", "db"}, []string{"migrate"}) },
			update:     func() *pkgstate.State { return publicationTestState("fresh", []string{"cache"}, nil) },
			scope:      &StatePublicationScope{Partials: []statepartials.PartialName{statepartials.PartialComponents}},
			components: map[string]string{"cache": "fresh"},
			actions:    map[string]string{"migrate": "new"},
			runnerID:   "runner-new",
			sandbox:    "sandbox-new",
			labels:     map[string]string{"team": "new"},
		},
		"full partial refresh leaves unrelated partials at latest": {
			latest: func() *pkgstate.State { return publicationTestState("new", []string{"api"}, []string{"migrate"}) },
			update: func() *pkgstate.State { return publicationTestState("fresh", nil, nil) },
			scope: &StatePublicationScope{Partials: []statepartials.PartialName{
				statepartials.PartialSandbox,
			}},
			components: map[string]string{"api": "new"},
			actions:    map[string]string{"migrate": "new"},
			runnerID:   "runner-new",
			sandbox:    "sandbox-fresh",
			labels:     map[string]string{"team": "new"},
		},
		"scoped update without latest starts from empty state": {
			latest: func() *pkgstate.State { return nil },
			update: func() *pkgstate.State {
				return publicationTestState("fresh", []string{"api", "db"}, []string{"migrate"})
			},
			scope:      &StatePublicationScope{ComponentNames: []string{"api"}},
			components: map[string]string{"api": "fresh"},
			actions:    map[string]string{},
		},
		"unknown partial is rejected": {
			latest:  func() *pkgstate.State { return publicationTestState("new", nil, nil) },
			update:  func() *pkgstate.State { return publicationTestState("fresh", nil, nil) },
			scope:   &StatePublicationScope{Partials: []statepartials.PartialName{"bogus"}},
			wantErr: "unknown state partial: bogus",
		},
		"missing update is rejected": {
			latest:  func() *pkgstate.State { return publicationTestState("new", nil, nil) },
			update:  func() *pkgstate.State { return nil },
			scope:   &StatePublicationScope{},
			wantErr: "state update is required",
		},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			merged, err := mergeStatePublication(tc.latest(), tc.update(), tc.scope)
			if tc.wantErr != "" {
				require.ErrorContains(t, err, tc.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.components, componentVersions(merged))
			assert.Equal(t, tc.actions, actionVersions(merged))
			if tc.runnerID != "" {
				require.NotNil(t, merged.Runner)
				assert.Equal(t, tc.runnerID, merged.Runner.ID)
			}
			if tc.sandbox != "" {
				require.NotNil(t, merged.Sandbox)
				assert.Equal(t, tc.sandbox, merged.Sandbox.Status)
			}
			if tc.labels != nil {
				assert.Equal(t, tc.labels, merged.Labels)
			}
			if tc.scope != nil {
				require.NotNil(t, merged.Install)
				assert.Equal(t, "inst-1", merged.Install.ID)
				if merged.Sandbox != nil {
					assert.Equal(t, merged.Sandbox.Status, merged.Install.Sandbox.Status)
				}
			}
		})
	}
}

func TestMergeStatePublicationStaleBaselines(t *testing.T) {
	type staleUpdate struct {
		scope  *StatePublicationScope
		mutate func(*pkgstate.State)
	}

	tests := map[string]struct {
		updates    []staleUpdate
		components map[string]string
		actions    map[string]string
	}{
		"sibling component updates from the same baseline are all retained": {
			updates: []staleUpdate{
				{
					scope:  &StatePublicationScope{ComponentNames: []string{"api"}},
					mutate: func(st *pkgstate.State) { st.Components["api"] = map[string]any{"status": "api-v2"} },
				},
				{
					scope:  &StatePublicationScope{ComponentNames: []string{"db"}},
					mutate: func(st *pkgstate.State) { st.Components["db"] = map[string]any{"status": "db-v2"} },
				},
				{
					scope:  &StatePublicationScope{ComponentNames: []string{"cache"}},
					mutate: func(st *pkgstate.State) { st.Components["cache"] = map[string]any{"status": "cache-v2"} },
				},
			},
			components: map[string]string{"api": "api-v2", "db": "db-v2", "cache": "cache-v2"},
			actions:    map[string]string{"migrate": "v1", "backup": "v1"},
		},
		"component and action updates from the same baseline are both retained": {
			updates: []staleUpdate{
				{
					scope:  &StatePublicationScope{ActionWorkflowNames: []string{"backup"}},
					mutate: func(st *pkgstate.State) { st.Actions.Workflows["backup"].ID = "backup-v2" },
				},
				{
					scope:  &StatePublicationScope{ComponentNames: []string{"db"}},
					mutate: func(st *pkgstate.State) { st.Components["db"] = map[string]any{"status": "db-v2"} },
				},
			},
			components: map[string]string{"api": "v1", "db": "db-v2", "cache": "v1"},
			actions:    map[string]string{"migrate": "v1", "backup": "backup-v2"},
		},
		"full refresh published after a targeted update replaces the partial": {
			updates: []staleUpdate{
				{
					scope:  &StatePublicationScope{ComponentNames: []string{"api"}},
					mutate: func(st *pkgstate.State) { st.Components["api"] = map[string]any{"status": "api-v2"} },
				},
				{
					scope: &StatePublicationScope{Partials: []statepartials.PartialName{statepartials.PartialComponents}},
					mutate: func(st *pkgstate.State) {
						st.Components = map[string]any{"db": map[string]any{"status": "db-full"}}
					},
				},
			},
			components: map[string]string{"db": "db-full"},
			actions:    map[string]string{"migrate": "v1", "backup": "v1"},
		},
		"targeted update published after a full refresh keeps the refreshed siblings": {
			updates: []staleUpdate{
				{
					scope: &StatePublicationScope{Partials: []statepartials.PartialName{statepartials.PartialComponents}},
					mutate: func(st *pkgstate.State) {
						st.Components = map[string]any{
							"api": map[string]any{"status": "api-full"},
							"db":  map[string]any{"status": "db-full"},
						}
					},
				},
				{
					scope:  &StatePublicationScope{ComponentNames: []string{"db"}},
					mutate: func(st *pkgstate.State) { st.Components["db"] = map[string]any{"status": "db-v3"} },
				},
			},
			components: map[string]string{"api": "api-full", "db": "db-v3"},
			actions:    map[string]string{"migrate": "v1", "backup": "v1"},
		},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			baseline := func() *pkgstate.State {
				return publicationTestState("v1", []string{"api", "db", "cache"}, []string{"migrate", "backup"})
			}

			published := baseline()
			for _, u := range tc.updates {
				update := baseline()
				u.mutate(update)
				var err error
				published, err = mergeStatePublication(published, update, u.scope)
				require.NoError(t, err)
			}

			assert.Equal(t, tc.components, componentVersions(published))
			assert.Equal(t, tc.actions, actionVersions(published))
		})
	}
}

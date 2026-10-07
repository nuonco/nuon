package activities

import (
	"context"
	"fmt"
	"sync"
	"testing"

	"github.com/stretchr/testify/suite"
	"go.uber.org/fx"
	"go.uber.org/fx/fxtest"
	"gorm.io/gorm"

	pkgstate "github.com/nuonco/nuon/pkg/types/state"
	"github.com/nuonco/nuon/services/ctl-api/internal"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	statepartials "github.com/nuonco/nuon/services/ctl-api/internal/pkg/state"
	"github.com/nuonco/nuon/services/ctl-api/tests"
	"github.com/nuonco/nuon/services/ctl-api/tests/testseed"
)

type saveStateDeps struct {
	fx.In

	DB   *gorm.DB `name:"psql"`
	Cfg  *internal.Config
	Seed *testseed.Seeder
}

type SaveStateTestSuite struct {
	tests.BaseDBTestSuite

	app  *fxtest.App
	deps saveStateDeps
	acts *Activities
}

func TestSaveStateSuite(t *testing.T) {
	tests.SkipIfNotIntegration(t)
	suite.Run(t, new(SaveStateTestSuite))
}

func (s *SaveStateTestSuite) SetupSuite() {
	s.BaseDBTestSuite.SetupSuite()

	options := append(tests.CtlApiFXOptionsWithMocks(tests.TestOpts{T: s.T()}), fx.Populate(&s.deps))
	s.app = fxtest.New(s.T(), options...)
	s.app.RequireStart()
	s.SetDB(s.deps.DB)
	s.acts = &Activities{db: s.deps.DB, cfg: s.deps.Cfg}
}

func (s *SaveStateTestSuite) TearDownSuite() {
	s.app.RequireStop()
}

func (s *SaveStateTestSuite) seedInstall() (context.Context, *app.Install) {
	ctx := context.Background()
	ctx, _ = s.deps.Seed.EnsureAccount(ctx, s.T())
	ctx, _ = s.deps.Seed.EnsureOrg(ctx, s.T())

	testApp := s.deps.Seed.CreateApp(ctx, s.T())
	s.deps.Seed.CreateAppConfig(ctx, s.T(), testApp.ID)
	return ctx, s.deps.Seed.CreateInstall(ctx, s.T(), testApp)
}

func (s *SaveStateTestSuite) save(ctx context.Context, install *app.Install, st *pkgstate.State, scope *StatePublicationScope) *app.InstallState {
	row, err := s.acts.SaveState(ctx, &SaveStateRequest{
		State:           st,
		InstallID:       install.ID,
		TriggeredByID:   install.ID,
		TriggeredByType: "installs",
		GeneratedBy:     app.InstallStateGenerateSourceStateManager,
		Scope:           scope,
	})
	s.Require().NoError(err)
	return row
}

func (s *SaveStateTestSuite) rows(ctx context.Context, installID string) []app.InstallState {
	var rows []app.InstallState
	s.Require().NoError(s.deps.DB.WithContext(ctx).
		Where(app.InstallState{InstallID: installID}).
		Order("created_at ASC").
		Find(&rows).Error)
	return rows
}

func (s *SaveStateTestSuite) latest(ctx context.Context, installID string) *pkgstate.State {
	rows := s.rows(ctx, installID)
	s.Require().NotEmpty(rows)
	return rows[len(rows)-1].State
}

func (s *SaveStateTestSuite) TestConcurrentStaleTargetedSnapshotsRetainBothUpdates() {
	ctx, install := s.seedInstall()
	baseline := func() *pkgstate.State {
		st := publicationTestState("v1", []string{"api", "db"}, []string{"migrate", "backup"})
		st.ID = install.ID
		return st
	}
	s.save(ctx, install, baseline(), nil)

	apiUpdate := baseline()
	apiUpdate.Components["api"] = map[string]any{"status": "api-v2"}
	backupUpdate := baseline()
	backupUpdate.Actions.Workflows["backup"].ID = "backup-v2"
	dbUpdate := baseline()
	dbUpdate.Components["db"] = map[string]any{"status": "db-v2"}

	updates := []struct {
		state *pkgstate.State
		scope *StatePublicationScope
	}{
		{state: apiUpdate, scope: &StatePublicationScope{ComponentNames: []string{"api"}}},
		{state: backupUpdate, scope: &StatePublicationScope{ActionWorkflowNames: []string{"backup"}}},
		{state: dbUpdate, scope: &StatePublicationScope{ComponentNames: []string{"db"}}},
	}

	start := make(chan struct{})
	errs := make(chan error, len(updates))
	var wg sync.WaitGroup
	for _, u := range updates {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, err := s.acts.SaveState(ctx, &SaveStateRequest{
				State:           u.state,
				InstallID:       install.ID,
				TriggeredByID:   install.ID,
				TriggeredByType: "installs",
				GeneratedBy:     app.InstallStateGenerateSourceStateManager,
				Scope:           u.scope,
			})
			errs <- err
		}()
	}
	close(start)
	wg.Wait()
	close(errs)
	for err := range errs {
		s.Require().NoError(err)
	}

	latest := s.latest(ctx, install.ID)
	s.Equal(map[string]string{"api": "api-v2", "db": "db-v2"}, componentVersions(latest))
	s.Equal(map[string]string{"migrate": "v1", "backup": "backup-v2"}, actionVersions(latest))
	s.Require().NotNil(latest.Install)
	s.Equal(install.ID, latest.Install.ID)
}

func (s *SaveStateTestSuite) TestManyConcurrentStaleComponentSnapshotsRetainEveryUpdate() {
	ctx, install := s.seedInstall()
	names := make([]string, 8)
	for i := range names {
		names[i] = fmt.Sprintf("component-%d", i)
	}
	baseline := func() *pkgstate.State {
		st := publicationTestState("v1", names, nil)
		st.ID = install.ID
		return st
	}
	s.save(ctx, install, baseline(), nil)

	start := make(chan struct{})
	errs := make(chan error, len(names))
	var wg sync.WaitGroup
	for _, name := range names {
		update := baseline()
		update.Components[name] = map[string]any{"status": name + "-v2"}
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, err := s.acts.SaveState(ctx, &SaveStateRequest{
				State:           update,
				InstallID:       install.ID,
				TriggeredByID:   install.ID,
				TriggeredByType: "installs",
				GeneratedBy:     app.InstallStateGenerateSourceStateManager,
				Scope:           &StatePublicationScope{ComponentNames: []string{name}},
			})
			errs <- err
		}()
	}
	close(start)
	wg.Wait()
	close(errs)
	for err := range errs {
		s.Require().NoError(err)
	}

	want := make(map[string]string, len(names))
	for _, name := range names {
		want[name] = name + "-v2"
	}
	s.Equal(want, componentVersions(s.latest(ctx, install.ID)))

	rows := s.rows(ctx, install.ID)
	s.Require().Len(rows, len(names)+1)
	for i := 1; i < len(rows); i++ {
		s.True(rows[i].CreatedAt.After(rows[i-1].CreatedAt), "row %d must be published after row %d", i, i-1)
	}
}

func (s *SaveStateTestSuite) TestPublicationScopes() {
	cases := map[string]struct {
		update     func(installID string) *pkgstate.State
		scope      *StatePublicationScope
		components map[string]string
		actions    map[string]string
		sandbox    string
	}{
		"full partial refresh replaces only its partial": {
			update: func(installID string) *pkgstate.State {
				st := publicationTestState("fresh", []string{"cache"}, nil)
				st.ID = installID
				return st
			},
			scope:      &StatePublicationScope{Partials: []statepartials.PartialName{statepartials.PartialComponents}},
			components: map[string]string{"cache": "fresh"},
			actions:    map[string]string{"migrate": "v1"},
			sandbox:    "sandbox-v1",
		},
		"targeted refresh ignores stale unrelated partials": {
			update: func(installID string) *pkgstate.State {
				st := publicationTestState("stale", []string{"api", "db"}, nil)
				st.ID = installID
				st.Components["api"] = map[string]any{"status": "api-v2"}
				return st
			},
			scope:      &StatePublicationScope{ComponentNames: []string{"api"}},
			components: map[string]string{"api": "api-v2", "db": "v1"},
			actions:    map[string]string{"migrate": "v1"},
			sandbox:    "sandbox-v1",
		},
		"legacy save without scope replaces the snapshot": {
			update: func(installID string) *pkgstate.State {
				st := publicationTestState("legacy", []string{"api"}, nil)
				st.ID = installID
				return st
			},
			components: map[string]string{"api": "legacy"},
			actions:    map[string]string{},
			sandbox:    "sandbox-legacy",
		},
	}

	for name, tc := range cases {
		s.Run(name, func() {
			ctx, install := s.seedInstall()
			initial := publicationTestState("v1", []string{"api", "db"}, []string{"migrate"})
			initial.ID = install.ID
			first := s.save(ctx, install, initial, nil)

			second := s.save(ctx, install, tc.update(install.ID), tc.scope)
			s.True(second.CreatedAt.After(first.CreatedAt))

			latest := s.latest(ctx, install.ID)
			s.Equal(tc.components, componentVersions(latest))
			s.Equal(tc.actions, actionVersions(latest))
			s.Require().NotNil(latest.Sandbox)
			s.Equal(tc.sandbox, latest.Sandbox.Status)
		})
	}
}

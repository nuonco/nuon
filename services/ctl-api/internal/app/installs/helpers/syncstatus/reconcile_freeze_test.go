package syncstatus_test

import (
	"context"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/installs/helpers/syncstatus"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
	queueclient "github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/client"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/queuenames"
)

func (s *ReadSuite) TestFreezeDependentsFollowConfigAndOverlap() {
	t, db := s.T(), s.deps.DB.WithContext(s.ctx)
	f := s.seed("A")
	h := syncstatus.New(s.deps.DB, s.deps.Installs, s.deps.Blob, s.deps.L)
	add := func(parent string) *app.InstallComponent {
		c := s.deps.Seed.CreateComponent(s.ctx, t, f.install.AppID, app.ComponentTypeTerraformModule)
		conn := s.deps.Seed.CreateTerraformComponentConfigConnection(s.ctx, t, c.ID, f.appConfig.ID)
		if parent != "" {
			require.NoError(t, db.Exec("UPDATE component_config_connections SET component_dependency_ids = ARRAY[?] WHERE id = ?", parent, conn.ID).Error)
		}
		require.NoError(t, db.Exec("UPDATE app_configs SET component_ids = array_append(component_ids, ?) WHERE id = ?", c.ID, f.appConfig.ID).Error)
		return s.deps.Seed.CreateInstallComponent(s.ctx, t, f.install.ID, c.ID)
	}
	child := add(f.ic.ComponentID)
	sibling := add("")
	change := func(id, scope, freeze string) *syncstatus.InstallReconcile {
		v, err := h.SetFreeze(s.ctx, f.install, &syncstatus.SetFreezeRequest{ResourceID: id, Scope: scope, FreezeID: freeze, Reason: "maintenance", Reminder: "2020-01-01"})
		require.NoError(t, err)
		return v
	}
	v := change(f.ic.ID, "dependents", "")
	origin := v.Freezes[0].ID
	require.NotEmpty(t, v.Freezes[0].CreatedByID)
	grandchild := add(child.ComponentID)
	v = change(child.ID, "both", "")
	holds := func(id string) []string {
		for _, r := range v.Resources {
			if r.ID == id {
				return r.FrozenBy
			}
		}
		t.Fatalf("missing resource %s", id)
		return nil
	}
	require.Empty(t, holds(f.ic.ID))
	require.Empty(t, holds(sibling.ID))
	require.ElementsMatch(t, []string{f.ic.ID, child.ID}, holds(grandchild.ID))
	_, err := h.SetFreeze(s.ctx, f.install, &syncstatus.SetFreezeRequest{ResourceID: f.ic.ID, Scope: "both"})
	require.ErrorAs(t, err, new(stderr.ErrConflict))
	edit := &syncstatus.SetFreezeRequest{ResourceID: f.ic.ID, FreezeID: origin, Scope: "resource", Reason: "longer downtime"}
	v, err = h.SetFreeze(s.ctx, f.install, edit)
	require.NoError(t, err)
	require.Equal(t, []string{f.ic.ID}, holds(f.ic.ID))
	require.Equal(t, []string{child.ID}, holds(grandchild.ID))
	_, err = h.SetFreeze(s.ctx, f.install, edit)
	require.ErrorAs(t, err, new(stderr.ErrConflict))
	edit.Scope = "release"
	_, err = h.SetFreeze(s.ctx, f.install, edit)
	require.ErrorAs(t, err, new(stderr.ErrConflict))
	edit.ExpectedEdits = 1
	v, err = h.SetFreeze(s.ctx, f.install, edit)
	require.NoError(t, err)
	require.Empty(t, holds(f.ic.ID))
	page, err := h.ReleasedFreezes(s.ctx, f.install, "")
	require.NoError(t, err)
	require.Len(t, page.Freezes, 1)
	released := page.Freezes[0]
	require.Equal(t, origin, released.ID)
	require.NotEmpty(t, released.ReleasedByID)
	require.NotNil(t, released.ReleasedAt)
	require.Len(t, released.Revisions, 2)
	require.Equal(t, "maintenance", released.Revisions[0].Reason)
	require.Equal(t, "2020-01-01", released.Revisions[0].Reminder)
	require.Equal(t, "longer downtime", released.Revisions[1].Reason)
	require.Empty(t, released.Reminder)
	require.NotEmpty(t, released.Revisions[1].ActorID)
	page, err = h.ReleasedFreezes(s.ctx, f.install, origin)
	require.NoError(t, err)
	require.Empty(t, page.Freezes)
	require.Equal(t, []string{child.ID}, holds(grandchild.ID))
	v = change(f.ic.ID, "resource", "")
	require.Equal(t, []string{f.ic.ID}, holds(f.ic.ID))
	require.Equal(t, []string{child.ID}, holds(child.ID))
	_, err = h.SetFreeze(s.ctx, f.install, &syncstatus.SetFreezeRequest{ResourceID: f.ic.ID, Scope: "release", FreezeID: origin})
	require.ErrorAs(t, err, new(stderr.ErrConflict))
}

func (s *ReadSuite) TestFreezeExpiration() {
	t, db := s.T(), s.deps.DB.WithContext(s.ctx)
	f := s.seed("A")
	h := syncstatus.New(s.deps.DB, s.deps.Installs, s.deps.Blob, s.deps.L)
	_, err := h.SetReconcileMode(s.ctx, f.install.OrgID, f.install.ID, &syncstatus.SetReconcileModeRequest{Mode: app.InstallReconcileModeManual})
	require.NoError(t, err)
	req := &syncstatus.SetFreezeRequest{ResourceID: f.ic.ID, Scope: "resource", Reminder: "2020-01-01", DurationMinutes: 90}
	view, err := h.SetFreeze(s.ctx, f.install, req)
	require.NoError(t, err)
	hold := view.Freezes[0]
	require.WithinDuration(t, hold.CreatedAt.Add(90*time.Minute), *hold.ExpiresAt, time.Millisecond)
	req.FreezeID, req.DurationMinutes = hold.ID, 0
	view, err = h.SetFreeze(s.ctx, f.install, req)
	require.NoError(t, err)
	require.Nil(t, view.Freezes[0].ExpiresAt)
	require.Equal(t, req.Reminder, view.Freezes[0].Reminder)
	require.NoError(t, h.ExpireFreezes(context.Background()))
	future := time.Now().Add(time.Hour)
	req.ExpectedEdits, req.ExpiresAt, req.Reminder = 1, &future, ""
	view, err = h.SetFreeze(s.ctx, f.install, req)
	require.NoError(t, err)
	require.Empty(t, view.Freezes[0].Reminder)
	require.WithinDuration(t, future, *view.Freezes[0].ExpiresAt, time.Millisecond)
	past := time.Now().Add(-time.Minute).UTC().Truncate(time.Microsecond)
	require.NoError(t, db.Model(&hold).Update("expires_at", past).Error)
	view, err = h.ReadReconcileSummary(s.ctx, f.install)
	require.NoError(t, err)
	require.Empty(t, view.Freezes)
	req.ExpectedEdits = 2
	_, err = h.SetFreeze(s.ctx, f.install, req)
	require.ErrorAs(t, err, new(stderr.ErrConflict))
	req.FreezeID, req.ExpectedEdits, req.ExpiresAt = "", 0, nil
	_, err = h.SetFreeze(s.ctx, f.install, req)
	require.NoError(t, err)
	require.NoError(t, h.ExpireFreezes(context.Background()))
	view, err = h.ReadReconcileSummary(s.ctx, f.install)
	require.NoError(t, err)
	require.Len(t, view.Freezes, 1)
	require.NotEqual(t, hold.ID, view.Freezes[0].ID)
	require.Nil(t, view.LatestRun)
	history, err := h.ReleasedFreezes(s.ctx, f.install, "")
	require.NoError(t, err)
	require.Len(t, history.Freezes, 1)
	released := history.Freezes[0]
	require.True(t, released.Expired)
	require.True(t, past.Equal(*released.ReleasedAt))
	require.Empty(t, released.ReleasedByID)
	require.False(t, released.RecheckPending)
	require.Len(t, released.Revisions, 3)
	require.Nil(t, released.Revisions[1].ExpiresAt)
}

func (s *ReadSuite) TestFreezeCycleBoundary() {
	s.checkFreezeCycleBoundary(false)
}

func (s *ReadSuite) TestFreezeExpirationCycleBoundary() {
	s.checkFreezeCycleBoundary(true)
}

func (s *ReadSuite) checkFreezeCycleBoundary(expire bool) {
	t, db := s.T(), s.deps.DB.WithContext(s.ctx)
	f := s.seed("A")
	s.target(f, "A")
	require.NoError(t, db.Exec(`UPDATE orgs SET features = features || '{"reconcile":true}'::jsonb WHERE id = ?`, f.install.OrgID).Error)
	h := syncstatus.New(s.deps.DB, s.deps.Installs, s.deps.Blob, s.deps.L)
	group := &app.RunnerGroup{OwnerID: f.install.ID, OwnerType: "installs", Type: app.RunnerGroupTypeInstall, Platform: app.AppRunnerTypeAWS}
	require.NoError(t, db.Create(group).Error)
	runner := &app.Runner{RunnerGroupID: group.ID, Name: "runner-" + f.install.ID, DisplayName: "runner", Status: app.RunnerStatusActive, StatusDescription: "active"}
	require.NoError(t, db.Create(runner).Error)
	require.NoError(t, db.Create(&app.RunnerProcess{RunnerID: runner.ID, Type: app.RunnerProcessTypeInstall, CompositeStatus: app.CompositeStatus{Status: app.Status(app.RunnerProcessStatusActive)}}).Error)
	q := (&queueclient.CreateQueueRequest{OrgID: &f.install.OrgID, OwnerType: "installs", OwnerID: f.install.ID, Name: queuenames.InstallWorkflowsQueueName, Namespace: "installs", MaxDepth: 10, MaxInFlight: 1}).Queue()
	require.NoError(t, db.Create(&q).Error)
	mode := func(m app.InstallReconcileMode) *syncstatus.InstallReconcile {
		view, err := h.SetReconcileMode(s.ctx, f.install.OrgID, f.install.ID, &syncstatus.SetReconcileModeRequest{Mode: m})
		require.NoError(t, err)
		return view
	}
	v := mode(app.InstallReconcileModeManual)
	stack := v.Stack.ID
	freeze := func(id string) *syncstatus.InstallReconcile {
		scope := "resource"
		if id == stack {
			scope = "dependents"
		}
		view, err := h.SetFreeze(s.ctx, f.install, &syncstatus.SetFreezeRequest{ResourceID: id, Scope: scope})
		require.NoError(t, err)
		return view
	}
	release := func(hold app.InstallReconcileFreeze) *syncstatus.InstallReconcile {
		view, err := h.SetFreeze(s.ctx, f.install, &syncstatus.SetFreezeRequest{ResourceID: hold.ResourceID, Scope: "release", FreezeID: hold.ID})
		require.NoError(t, err)
		return view
	}
	hold := freeze(stack).Freezes[0]
	require.Len(t, mode(app.InstallReconcileModeOff).Freezes, 1)
	v = mode(app.InstallReconcileModeContinuous)
	require.Nil(t, v.LatestRun)
	for _, r := range v.Resources {
		require.Equal(t, []string{stack}, r.FrozenBy)
	}
	mode(app.InstallReconcileModeManual)
	require.Nil(t, release(hold).LatestRun)
	v = mode(app.InstallReconcileModeContinuous)
	require.NotNil(t, v.LatestRun)
	first := v.LatestRun
	require.True(t, first.Active)
	hold = freeze(f.ic.ID).Freezes[0]
	var cycle app.InstallReconcileCycle
	require.NoError(t, db.Where(app.InstallReconcileCycle{ID: first.ID}).Take(&cycle).Error)
	require.Contains(t, cycle.ResourceIDs, f.ic.ID)
	v = release(hold)
	require.Equal(t, first.ID, v.LatestRun.ID)
	require.True(t, v.LatestRun.FollowUp)
	freeze(stack)
	require.NoError(t, db.Table("install_workflows").Where("id = ?", first.WorkflowID).Updates(map[string]any{"status": app.CompositeStatus{Status: app.StatusError}, "finished_at": time.Now()}).Error)
	require.NoError(t, h.ReconcileFinished(s.ctx, first.WorkflowID))
	_, err := h.RetryReconcile(s.ctx, f.install, &cycle, first.WorkflowID, "retry-held")
	require.ErrorContains(t, err, "frozen")
	v, err = h.ReadReconcileSummary(s.ctx, f.install)
	require.NoError(t, err)
	require.True(t, v.RetryBlockedByFreeze)
	stackHold := v.Freezes[0]
	require.Equal(t, "sandbox", string(v.Resources[0].Kind))
	freeze(v.Resources[0].ID)
	finished := make(chan error, 1)
	go func() { finished <- h.ReconcileFinished(s.ctx, first.WorkflowID) }()
	if expire {
		require.NoError(t, db.Model(&stackHold).Update("expires_at", time.Now().Add(-time.Minute)).Error)
		expired := make(chan error, 1)
		go func() { expired <- h.ExpireFreezes(context.Background()) }()
		require.NoError(t, h.ExpireFreezes(context.Background()))
		require.NoError(t, <-expired)
	} else {
		release(stackHold)
	}
	require.NoError(t, <-finished)
	v, err = h.ReadReconcileSummary(s.ctx, f.install)
	require.NoError(t, err)
	require.NotEqual(t, first.ID, v.LatestRun.ID)
	var next app.InstallReconcileCycle
	require.NoError(t, db.Where(app.InstallReconcileCycle{ID: v.LatestRun.ID}).Take(&next).Error)
	require.ElementsMatch(t, []string{f.ic.ID}, next.ResourceIDs)
	require.Len(t, next.Evidence.Resources, 1)
	require.Equal(t, f.ic.ID, next.Evidence.Resources[0].ResourceID)
	require.Len(t, next.Evidence.Freezes, 1)
	require.Equal(t, v.Freezes[0].ID, next.Evidence.Freezes[0].FreezeID)
	require.Contains(t, next.Evidence.Freezes[0].Resources, v.Resources[0].ID)
	history, err := h.ReadReconcileHistory(s.ctx, f.install, v.Resources[0].ID, "")
	require.NoError(t, err)
	require.NotEmpty(t, history.Runs)
	require.Equal(t, next.ID, history.Runs[0].ID)
	require.NoError(t, h.ReconcileFinished(s.ctx, first.WorkflowID))
	var count int64
	require.NoError(t, db.Model(&app.InstallReconcileCycle{}).Where(app.InstallReconcileCycle{InstallID: f.install.ID}).Count(&count).Error)
	require.EqualValues(t, 2, count)
}

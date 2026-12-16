package syncstatus_test

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/pkg/shortid/domains"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/installs/helpers/syncstatus"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
	flowclient "github.com/nuonco/nuon/services/ctl-api/internal/pkg/flow/client"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/flow/signals/executeflow"
	"github.com/nuonco/nuon/services/ctl-api/tests/testseed"
)

func (s *ReadSuite) TestReconcileHoldsDeployAccess() {
	f := s.seed("A")
	setReconcileFlag := func(on bool) {
		value := `{"reconcile":false}`
		if on {
			value = `{"reconcile":true}`
		}
		require.NoError(s.T(), s.deps.DB.WithContext(s.ctx).Model(&app.Org{}).
			Where(app.Org{ID: f.install.OrgID}).
			Update("features", gorm.Expr("features || ?::jsonb", value)).Error)
	}
	reprovision := func(planOnly bool) (*app.Workflow, error) {
		return s.deps.Installs.CreateWorkflow(s.ctx, f.install.ID, app.WorkflowTypeReprovision, map[string]string{}, planOnly, nil)
	}
	requireConflict := func(err error, contains string) {
		var conflict stderr.ErrConflict
		require.True(s.T(), errors.As(err, &conflict), "expected a conflict, got %v", err)
		require.Contains(s.T(), conflict.Description, contains)
	}

	reconcile := s.deps.Seed.CreateWorkflow(s.ctx, s.T(), f.install.ID, app.WorkflowTypeReconcile,
		testseed.WithWorkflowStatus(app.CompositeStatus{Status: app.StatusInProgress}))

	setReconcileFlag(false)
	_, err := reprovision(false)
	require.NoError(s.T(), err, "orgs without the flag never hold the lock")

	setReconcileFlag(true)
	_, err = reprovision(false)
	requireConflict(err, "being reconciled")

	_, err = reprovision(true)
	require.NoError(s.T(), err, "plan-only runs change nothing and stay allowed")

	require.NoError(s.T(), s.deps.DB.WithContext(s.ctx).Model(reconcile).
		Update("status", app.CompositeStatus{Status: app.StatusError}).Error)
	_, err = reprovision(false)
	requireConflict(err, "being reconciled")

	require.NoError(s.T(), s.deps.DB.WithContext(s.ctx).Model(reconcile).
		Update("status", app.CompositeStatus{Status: app.StatusCancelled}).Error)
	running, err := reprovision(false)
	require.NoError(s.T(), err, "a cancelled reconcile releases the install")

	h := syncstatus.New(s.deps.DB, s.deps.Installs, s.deps.Blob, s.deps.L)
	_, err = h.StartReconcile(s.ctx, f.install.OrgID, f.install.ID, &syncstatus.StartReconcileRequest{
		Stage: 1, RequestID: "reconcile-moved", ExpectedAppConfigID: "acv-stale",
	})
	requireConflict(err, "desired app branch run changed")

	_, err = h.StartReconcile(s.ctx, f.install.OrgID, f.install.ID, &syncstatus.StartReconcileRequest{
		Stage: 1, RequestID: "reconcile-busy", ExpectedAppConfigID: f.install.AppConfigID,
	})
	requireConflict(err, running.ID)
}

func (s *ReadSuite) linkCycle(wf *app.Workflow) {
	db := s.deps.DB.WithContext(s.ctx)
	cycle := app.InstallReconcileCycle{ID: domains.NewInstallReconcileCycleID(), OrgID: wf.OrgID, InstallID: wf.OwnerID, ReconcileTarget: *wf.Request.Reconcile}
	require.NoError(s.T(), db.Create(&cycle).Error)
	require.NoError(s.T(), db.Model(wf).Select("request").Updates(wf).Error)
	require.NoError(s.T(), db.Table(wf.TableName()).Where("id = ?", wf.ID).Updates(map[string]any{"reconcile_cycle_id": cycle.ID, "cycle_sequence": 1}).Error)
}

func (s *ReadSuite) TestReconcilePhaseFollowsTheLatestAttempt() {
	f := s.seed("A")
	wf := s.deps.Seed.CreateWorkflow(s.ctx, s.T(), f.install.ID, app.WorkflowTypeReconcile,
		testseed.WithWorkflowStatus(app.CompositeStatus{Status: app.StatusInProgress}))
	wf.Request = &app.WorkflowRequest{Reconcile: &app.ReconcileTarget{Stage: 1, ResourceIDs: []string{f.ic.ID}}}
	s.linkCycle(wf)

	attempt := func(status app.Status, retried bool) *app.WorkflowStep {
		step := s.deps.Seed.CreateWorkflowStep(s.ctx, s.T(), wf.ID,
			testseed.WithStepStatus(app.CompositeStatus{Status: status}))
		resourceID := f.ic.ID
		require.NoError(s.T(), s.deps.DB.WithContext(s.ctx).Model(step).Updates(map[string]any{
			"metadata": pgtype.Hstore{syncstatus.ReconcileResourceStepMetadataKey: &resourceID},
			"retried":  retried,
		}).Error)
		return step
	}
	phase := func() (syncstatus.InstallReconcilePhase, string) {
		var install app.Install
		require.NoError(s.T(), s.deps.DB.WithContext(s.ctx).First(&install, "id = ?", f.install.ID).Error)
		view, err := syncstatus.New(s.deps.DB, s.deps.Installs, s.deps.Blob, s.deps.L).ReadReconcile(s.ctx, &install)
		require.NoError(s.T(), err)
		for _, res := range view.Resources {
			if res.ID == f.ic.ID {
				return res.Phase, res.PhaseStepID
			}
		}
		s.T().Fatalf("install component %s missing from reconcile view", f.ic.ID)
		return "", ""
	}

	attempt(app.StatusError, true)
	latest := attempt(app.StatusError, false)
	got, stepID := phase()
	require.Equal(s.T(), syncstatus.InstallReconcilePhaseFailed, got)
	require.Equal(s.T(), latest.ID, stepID)

	require.NoError(s.T(), s.deps.DB.WithContext(s.ctx).Model(latest).Update("retried", true).Error)
	attempt(app.StatusSuccess, false)
	got, _ = phase()
	require.Equal(s.T(), syncstatus.InstallReconcilePhaseReconciled, got)
}

type stubCanceller struct {
	graceful []string
	forced   []string
}

func (c *stubCanceller) GracefulCancelWorkflow(_ context.Context, req *flowclient.GracefulCancelWorkflowRequest) (*executeflow.GracefulCancelResponse, error) {
	c.graceful = append(c.graceful, req.InstallWorkflowID)
	return nil, nil
}

func (c *stubCanceller) CancelWorkflow(_ context.Context, req *flowclient.CancelWorkflowRequest) (*flowclient.CancelWorkflowResponse, error) {
	c.forced = append(c.forced, req.InstallWorkflowID)
	return nil, nil
}

func (s *ReadSuite) TestReconcileModeAdmissionAndCircuitBreaker() {
	f := s.seed("B")
	setReconcileFlag := func(on bool) {
		value := `{"reconcile":false}`
		if on {
			value = `{"reconcile":true}`
		}
		require.NoError(s.T(), s.deps.DB.WithContext(s.ctx).Model(&app.Org{}).
			Where(app.Org{ID: f.install.OrgID}).
			Update("features", gorm.Expr("features || ?::jsonb", value)).Error)
	}
	setReconcileFlag(true)

	canceller := &stubCanceller{}
	h := syncstatus.New(s.deps.DB, s.deps.Installs, s.deps.Blob, s.deps.L).WithCanceller(canceller)

	running := s.deps.Seed.CreateWorkflow(s.ctx, s.T(), f.install.ID, app.WorkflowTypeReprovision,
		testseed.WithWorkflowStatus(app.CompositeStatus{Status: app.StatusInProgress}))

	_, err := h.SetReconcileMode(s.ctx, f.install.OrgID, f.install.ID, &syncstatus.SetReconcileModeRequest{
		Mode: app.InstallReconcileModeManual,
	})
	var conflict stderr.ErrConflict
	require.True(s.T(), errors.As(err, &conflict), "expected 409 while deploy is active, got %v", err)

	view, err := h.SetReconcileMode(s.ctx, f.install.OrgID, f.install.ID, &syncstatus.SetReconcileModeRequest{
		Mode:                    app.InstallReconcileModeManual,
		CancelActiveDeployments: true,
	})
	require.NoError(s.T(), err)
	require.Equal(s.T(), app.InstallReconcileModeManual, view.Mode)
	require.True(s.T(), view.Draining)
	require.Equal(s.T(), []string{running.ID}, canceller.graceful)

	_, err = s.deps.Installs.CreateWorkflow(s.ctx, f.install.ID, app.WorkflowTypeReprovision, map[string]string{}, false, nil)
	require.True(s.T(), errors.As(err, &conflict), "manual mode must block ad-hoc deploys")

	require.NoError(s.T(), s.deps.Installs.CheckReconcileExclusive(s.ctx, f.install.ID, app.WorkflowTypeActionWorkflowRun, map[string]string{}, false),
		"action workflows stay allowed in reconcile mode")
	_, err = s.deps.Installs.CreateWorkflow(s.ctx, f.install.ID, app.WorkflowTypeReprovision, map[string]string{}, true, nil)
	require.NoError(s.T(), err, "plan-only runs stay allowed in reconcile mode")

	setReconcileFlag(false)
	_, err = s.deps.Installs.CreateWorkflow(s.ctx, f.install.ID, app.WorkflowTypeReprovision, map[string]string{}, false, nil)
	require.NoError(s.T(), err, "disabling the org flag must ignore stored mode")
	setReconcileFlag(true)

	require.NoError(s.T(), s.deps.DB.WithContext(s.ctx).Model(&app.Workflow{}).
		Where(app.Workflow{OwnerID: f.install.ID, OwnerType: "installs"}).
		Update("status", app.CompositeStatus{Status: app.StatusCancelled}).Error)

	for i := range 3 {
		wf := s.deps.Seed.CreateWorkflow(s.ctx, s.T(), f.install.ID, app.WorkflowTypeReconcile,
			testseed.WithWorkflowStatus(app.CompositeStatus{Status: app.StatusSuccess}))
		wf.Request = &app.WorkflowRequest{
			RequestID: fmt.Sprintf("continuous-drift-%d", i),
			Reconcile: &app.ReconcileTarget{
				Stage:       1,
				ResourceIDs: []string{f.ic.ID},
				Trigger:     "continuous",
				DriftKind:   "state-drift",
			},
		}
		s.linkCycle(wf)
		step := s.deps.Seed.CreateWorkflowStep(s.ctx, s.T(), wf.ID,
			testseed.WithStepStatus(app.CompositeStatus{Status: app.StatusSuccess}))
		resID := f.ic.ID
		require.NoError(s.T(), s.deps.DB.WithContext(s.ctx).Model(step).Update("metadata",
			pgtype.Hstore{syncstatus.ReconcileResourceStepMetadataKey: &resID}).Error)
	}

	view, err = h.SetReconcileMode(s.ctx, f.install.OrgID, f.install.ID, &syncstatus.SetReconcileModeRequest{
		Mode: app.InstallReconcileModeContinuous,
	})
	require.NoError(s.T(), err)
	require.Equal(s.T(), app.InstallReconcileModeContinuous, view.Mode)
	var flagged bool
	for _, res := range view.Resources {
		if res.ID == f.ic.ID {
			flagged = res.KeepsDrifting
		}
	}
	require.True(s.T(), flagged, "3 continuous state-drift reconciles in 1h must trip keeps_drifting")

	view, err = h.SetReconcileMode(s.ctx, f.install.OrgID, f.install.ID, &syncstatus.SetReconcileModeRequest{
		Mode:                    app.InstallReconcileModeOff,
		CancelActiveDeployments: true,
	})
	require.NoError(s.T(), err)
	require.Equal(s.T(), app.InstallReconcileModeOff, view.Mode)
}

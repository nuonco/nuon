package syncstatus_test

import (
	"errors"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/installs/helpers/syncstatus"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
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

func (s *ReadSuite) TestReconcilePhaseFollowsTheLatestAttempt() {
	f := s.seed("A")
	wf := s.deps.Seed.CreateWorkflow(s.ctx, s.T(), f.install.ID, app.WorkflowTypeReconcile,
		testseed.WithWorkflowStatus(app.CompositeStatus{Status: app.StatusInProgress}))
	wf.Request = &app.WorkflowRequest{Reconcile: &app.ReconcileTarget{Stage: 1, ResourceIDs: []string{f.ic.ID}}}
	require.NoError(s.T(), s.deps.DB.WithContext(s.ctx).Model(wf).Select("request").Updates(wf).Error)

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

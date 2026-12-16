package helpers_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	installhelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/installs/helpers"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
)

func TestReactivateMarketplaceInstallRestoresSuspension(t *testing.T) {
	db := appliedHistoryPostgres(t)
	require.NoError(t, db.AutoMigrate(&app.InstallConfig{}, &app.Queue{}))
	helpers := installhelpers.New(installhelpers.Params{DB: db, L: zap.NewNop()})

	cases := []struct {
		name         string
		before       app.InstallApprovalOption
		dropSavedOpt bool
		wantRestored app.InstallApprovalOption
	}{
		{name: "approve-all", before: app.InstallApprovalOptionApproveAll, wantRestored: app.InstallApprovalOptionApproveAll},
		{name: "prompt", before: app.InstallApprovalOptionPrompt, wantRestored: app.InstallApprovalOptionPrompt},
		{name: "suspended before the option was saved", before: app.InstallApprovalOptionPrompt, dropSavedOpt: true, wantRestored: app.InstallApprovalOptionApproveAll},
	}
	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			n := 10 + i
			orgID := historyID("org", n)
			ctx := cctx.SetAccountIDContext(cctx.SetOrgIDContext(context.Background(), orgID), historyID("account", n))
			install := app.Install{
				ID:          historyID("install", n),
				Name:        fmt.Sprintf("acme-reactivate-%d", n),
				OrgID:       orgID,
				CreatedByID: historyID("account", n),
				AppConfigID: historyID("config", n),
				Labels: map[string]string{
					app.InstallLabelAgreementID: "agmt-acme",
				},
			}
			persistHistoryRow(t, db, &install)
			persistHistoryRow(t, db, &app.InstallConfig{
				ID:             historyID("installcfg", n),
				OrgID:          orgID,
				CreatedByID:    historyID("account", n),
				InstallID:      install.ID,
				ApprovalOption: tc.before,
			})

			require.NoError(t, helpers.SuspendMarketplaceInstall(ctx, &install, "expired"))
			var cfg app.InstallConfig
			require.NoError(t, db.Where(app.InstallConfig{InstallID: install.ID}).First(&cfg).Error)
			require.Equal(t, app.InstallApprovalOptionPrompt, cfg.ApprovalOption)
			require.Equal(t, string(tc.before), install.Labels[app.InstallLabelPreSuspendApproval])

			require.NoError(t, helpers.SuspendMarketplaceInstall(ctx, &install, "expired"))
			require.Equal(t, string(tc.before), install.Labels[app.InstallLabelPreSuspendApproval])

			if tc.dropSavedOpt {
				delete(install.Labels, app.InstallLabelPreSuspendApproval)
			}
			require.NoError(t, helpers.ReactivateMarketplaceInstall(ctx, &install, "agmt-acme", "ACTIVE"))

			require.NoError(t, db.Where(app.InstallConfig{InstallID: install.ID}).First(&cfg).Error)
			require.Equal(t, tc.wantRestored, cfg.ApprovalOption)
			var reloaded app.Install
			require.NoError(t, db.Where(app.Install{ID: install.ID}).First(&reloaded).Error)
			require.Equal(t, "active", reloaded.Labels[app.InstallLabelAgreementStatus])
			require.NotContains(t, reloaded.Labels, app.InstallLabelPreSuspendApproval)
			require.False(t, installhelpers.MarketplaceAgreementEnded(&reloaded))
		})
	}
}

func TestMarketplaceDeprovisionWorkflowIsKeyedByAgreement(t *testing.T) {
	db := appliedHistoryPostgres(t)
	helpers := installhelpers.New(installhelpers.Params{DB: db, L: zap.NewNop()})

	orgID := historyID("org", 2)
	ctx := cctx.SetOrgIDContext(context.Background(), orgID)
	install := app.Install{
		ID:          historyID("install", 2),
		Name:        "acme-2",
		OrgID:       orgID,
		CreatedByID: historyID("account", 2),
		AppConfigID: historyID("config", 2),
	}
	persistHistoryRow(t, db, &install)

	wf, err := helpers.MarketplaceDeprovisionWorkflow(ctx, &install, "agmt-acme")
	require.NoError(t, err)
	require.Nil(t, wf)

	requestID, hash, err := installhelpers.MarketplaceDeprovisionRequest("agmt-acme")
	require.NoError(t, err)
	persistHistoryRow(t, db, &app.Workflow{
		ID:          historyID("workflow", 2),
		OrgID:       orgID,
		OwnerID:     install.ID,
		OwnerType:   "installs",
		CreatedByID: historyID("account", 2),
		Type:        app.WorkflowTypeDeprovision,
		Request:     &app.WorkflowRequest{RequestID: requestID, RequestHash: hash},
	})

	wf, err = helpers.MarketplaceDeprovisionWorkflow(ctx, &install, "agmt-acme")
	require.NoError(t, err)
	require.NotNil(t, wf)

	wf, err = helpers.MarketplaceDeprovisionWorkflow(ctx, &install, "agmt-other")
	require.NoError(t, err)
	require.Nil(t, wf)
}

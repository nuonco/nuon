package helpers_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"github.com/nuonco/nuon/pkg/labels"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	installhelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/installs/helpers"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
)

func TestCreateWorkflowRejectsMarketplaceStackReprovision(t *testing.T) {
	db := appliedHistoryPostgres(t)
	require.NoError(t, db.AutoMigrate(&app.InstallConfig{}))
	helpers := installhelpers.New(installhelpers.Params{DB: db, L: zap.NewNop()})

	orgID := historyID("org", 0)
	accountID := historyID("account", 0)
	ctx := cctx.SetAccountIDContext(cctx.SetOrgIDContext(context.Background(), orgID), accountID)

	tests := map[string]struct {
		labels       labels.Labels
		workflowType app.WorkflowType
		metadata     map[string]string
		wantErr      bool
	}{
		"marketplace stack reprovision is rejected": {
			labels:       labels.Labels{app.InstallLabelAgreementID: "agmt-example"},
			workflowType: app.WorkflowTypeReprovisionStack,
			wantErr:      true,
		},
		"marketplace inputs only update is allowed": {
			labels:       labels.Labels{app.InstallLabelAgreementID: "agmt-example"},
			workflowType: app.WorkflowTypeInputUpdate,
			metadata:     map[string]string{app.WorkflowMetadataKeyInputsOnly: "true"},
		},
		"non-marketplace stack reprovision is allowed": {
			workflowType: app.WorkflowTypeReprovisionStack,
		},
	}

	n := 0
	for name, tt := range tests {
		n++
		t.Run(name, func(t *testing.T) {
			install := app.Install{
				ID:          historyID("install", n),
				Name:        fmt.Sprintf("install-%d", n),
				OrgID:       orgID,
				CreatedByID: accountID,
				AppConfigID: historyID("config", n),
				Labeled:     labels.Labeled{Labels: tt.labels},
			}
			persistHistoryRow(t, db, &install)

			metadata := map[string]string{}
			for k, v := range tt.metadata {
				metadata[k] = v
			}
			wf, err := helpers.CreateWorkflow(ctx, install.ID, tt.workflowType, metadata, false, nil)
			if !tt.wantErr {
				require.NoError(t, err)
				require.NotNil(t, wf)
				return
			}
			var userErr stderr.ErrUser
			require.ErrorAs(t, err, &userErr)
			var count int64
			require.NoError(t, db.Model(&app.Workflow{}).Where(app.Workflow{OwnerID: install.ID}).Count(&count).Error)
			require.Zero(t, count)
		})
	}
}

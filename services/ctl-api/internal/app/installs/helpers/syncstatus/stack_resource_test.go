package syncstatus

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/nuonco/nuon/pkg/labels"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
)

func TestStackResourceMarketplaceInstall(t *testing.T) {
	tests := map[string]struct {
		labels       labels.Labels
		applied      string
		wantCategory InstallResourceSyncStatusCategory
	}{
		"changed stack on a marketplace install is not resolvable": {
			labels:       labels.Labels{app.InstallLabelAgreementID: "agmt-example"},
			applied:      "cfg-old",
			wantCategory: InstallResourceSyncStatusCategoryUnknown,
		},
		"in sync stack on a marketplace install stays in sync": {
			labels:       labels.Labels{app.InstallLabelAgreementID: "agmt-example"},
			applied:      "cfg-new",
			wantCategory: InstallResourceSyncStatusCategoryInSync,
		},
		"changed stack on a regular install is resolvable": {
			applied:      "cfg-old",
			wantCategory: InstallResourceSyncStatusCategoryChangesNotApplied,
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			st := &installResourceSyncStatusState{
				install: &app.Install{
					ID:          "inst-example",
					AppConfigID: "cfg-new",
					Labeled:     labels.Labeled{Labels: tt.labels},
				},
				stack:        &app.InstallStack{ID: "stack-example", AppConfigRef: app.AppConfigRef{AppliedConfigID: tt.applied}},
				stackChanged: true,
			}

			res := st.stackResource()
			require.Equal(t, tt.wantCategory, res.Category)
			if tt.wantCategory == InstallResourceSyncStatusCategoryUnknown {
				require.Contains(t, res.Reason, "AWS Marketplace")
				require.Empty(t, res.DriftCauses)
				require.Error(t, validateResolvable(res))
			}
		})
	}
}

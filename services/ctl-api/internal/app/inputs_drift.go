package app

import (
	"github.com/jackc/pgx/v5/pgtype"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/plugins/migrations"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/plugins/views"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/viewsql"
)

const (
	InputsDriftView          = "inputs_drift_view_v1"
	InstallResourceStateView = "install_resource_state_view_v1"
)

type InputsDrift struct {
	ResourceType       string        `gorm:"->;-:migration"`
	OrgID              string        `gorm:"->;-:migration"`
	InstallID          string        `gorm:"->;-:migration"`
	ResourceID         string        `gorm:"->;-:migration"`
	LiveInputs         pgtype.Hstore `gorm:"type:hstore;->;-:migration"`
	DesiredInputs      pgtype.Hstore `gorm:"type:hstore;->;-:migration"`
	InputsState        string        `gorm:"->;-:migration"`
	PlannedInputs      pgtype.Hstore `gorm:"type:hstore;->;-:migration"`
	PlannedInputsState string        `gorm:"->;-:migration"`
	SensitiveInputs    pgtype.Hstore `gorm:"type:hstore;->;-:migration"`
}

func (d *InputsDrift) Views(db *gorm.DB) []migrations.View {
	return []migrations.View{
		{
			Name:          "install_run_outputs_view_v1",
			SQL:           viewsql.InstallRunOutputsViewV1,
			AlwaysReapply: true,
		},
		{
			Name:          "install_producer_outputs_view_v1",
			SQL:           viewsql.InstallProducerOutputsViewV1,
			AlwaysReapply: true,
		},
		{
			Name:          "install_output_drifts_view_v1",
			SQL:           viewsql.InstallOutputDriftsViewV1,
			AlwaysReapply: true,
		},
		{
			Name:          "install_output_change_deploys_view_v1",
			SQL:           viewsql.InstallOutputChangeDeploysViewV1,
			AlwaysReapply: true,
		},
		{
			Name:          InputsDriftView,
			SQL:           viewsql.InputsDriftViewV1,
			AlwaysReapply: true,
		},
		{
			Name:          InstallResourceStateView,
			SQL:           viewsql.InstallResourceStateViewV1,
			AlwaysReapply: true,
		},
		{
			Name:          views.DefaultViewName(db, &DriftedObject{}, 7),
			SQL:           viewsql.DriftsViewV7,
			AlwaysReapply: true,
		},
	}
}

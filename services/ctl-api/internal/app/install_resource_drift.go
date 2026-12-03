package app

import (
	"github.com/jackc/pgx/v5/pgtype"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/plugins/migrations"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/plugins/views"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/viewsql"
)

type InstallResourceDrift struct {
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

func (d *InstallResourceDrift) UseView() bool { return true }

func (d *InstallResourceDrift) ViewVersion() string { return "v1" }

func (d *InstallResourceDrift) Views(db *gorm.DB) []migrations.View {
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
			Name:          views.DefaultViewName(db, &InstallResourceDrift{}, 1),
			SQL:           viewsql.InstallResourceDriftsViewV1,
			AlwaysReapply: true,
		},
		{
			Name:          views.DefaultViewName(db, &DriftedObject{}, 7),
			SQL:           viewsql.DriftsViewV7,
			AlwaysReapply: true,
		},
	}
}

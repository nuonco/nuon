package app

import (
	"gorm.io/gorm"

	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/plugins/migrations"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/plugins/views"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/viewsql"
)

type DriftedObjectResourceType string

const (
	DriftedObjectResourceTypeInstallComponent DriftedObjectResourceType = "install_component"
	DriftedObjectResourceTypeInstallSandbox   DriftedObjectResourceType = "install_sandbox"
	DriftedObjectResourceTypeInstallStack     DriftedObjectResourceType = "install_stack"
)

type DriftedObject struct {
	ResourceType         DriftedObjectResourceType `json:"resource_type,omitzero" swaggertype:"string" gorm:"->;-:migration" temporaljson:"resource_type,omitzero,omitempty"`
	ResourceID           string                    `json:"resource_id,omitzero" gorm:"->;-:migration" temporaljson:"resource_id,omitzero,omitempty"`
	ResourceName         string                    `json:"resource_name,omitzero" gorm:"->;-:migration" temporaljson:"resource_name,omitzero,omitempty"`
	InstallID            string                    `json:"install_id,omitzero" gorm:"->;-:migration" temporaljson:"install_id,omitzero,omitempty"`
	OrgID                string                    `json:"org_id,omitzero" gorm:"->;-:migration" temporaljson:"org_id,omitzero,omitempty"`
	LiveID               string                    `json:"live_id,omitzero" gorm:"->;-:migration" temporaljson:"live_id,omitzero,omitempty"`
	LiveArtifactID       string                    `json:"live_artifact_id,omitzero" gorm:"->;-:migration" temporaljson:"live_artifact_id,omitzero,omitempty"`
	DriftCheckID         string                    `json:"drift_check_id,omitzero" gorm:"->;-:migration" temporaljson:"drift_check_id,omitzero,omitempty"`
	DriftCheckWorkflowID string                    `json:"drift_check_workflow_id,omitzero" gorm:"->;-:migration" temporaljson:"drift_check_workflow_id,omitzero,omitempty"`
}

func (d *DriftedObject) UseView() bool {
	return true
}

func (d *DriftedObject) ViewVersion() string {
	return "v6"
}

func (d *DriftedObject) Views(db *gorm.DB) []migrations.View {
	return []migrations.View{
		{
			Name:          views.DefaultViewName(db, &DriftedObject{}, 4),
			SQL:           viewsql.DriftsViewV4,
			AlwaysReapply: true,
		},
		{
			Name:          views.DefaultViewName(db, &DriftedObject{}, 5),
			SQL:           viewsql.DriftsViewV5,
			AlwaysReapply: true,
		},
		{
			Name:          views.DefaultViewName(db, &DriftedObject{}, 6),
			SQL:           viewsql.DriftsViewV6,
			AlwaysReapply: true,
		},
	}
}

func (d *DriftedObject) Indexes(db *gorm.DB) []migrations.Index {
	return nil
}

func (d *DriftedObject) BeforeCreate(tx *gorm.DB) error {

	return nil
}

func (d *DriftedObject) AfterQuery(tx *gorm.DB) error {
	return nil
}

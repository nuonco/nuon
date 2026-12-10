package app

import (
	"time"

	"gorm.io/gorm"
	"gorm.io/plugin/soft_delete"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/lib/pq"

	"github.com/nuonco/nuon/pkg/generics"
	"github.com/nuonco/nuon/pkg/shortid/domains"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/plugins/indexes"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/plugins/migrations"
)

type RunbookStepType string

const (
	RunbookStepTypeComponentDeploy    RunbookStepType = "component_deploy"
	RunbookStepTypeComponentTearDown  RunbookStepType = "component_tear_down"
	RunbookStepTypeAction             RunbookStepType = "action"
	RunbookStepTypeSandboxReprovision RunbookStepType = "sandbox_reprovision"
	RunbookStepTypeSandboxDeprovision RunbookStepType = "sandbox_deprovision"
	RunbookStepTypeSyncSecrets        RunbookStepType = "sync_secrets"
	RunbookStepTypeWaitForEvent       RunbookStepType = "wait_for_event"

	// RunbookStepTypeDeployLegacy is the prior name for component_deploy. Accepted
	// as input and canonicalized to component_deploy at ingress.
	RunbookStepTypeDeployLegacy RunbookStepType = "deploy"
)

type RunbookStepConfig struct {
	ID          string                `json:"id,omitzero" gorm:"primary_key;check:id_checker,char_length(id)=26" temporaljson:"id,omitzero,omitempty"`
	CreatedByID string                `json:"created_by_id,omitzero" gorm:"not null;default:null" temporaljson:"created_by_id,omitzero,omitempty"`
	CreatedBy   Account               `json:"-" temporaljson:"created_by,omitzero,omitempty"`
	CreatedAt   time.Time             `json:"created_at,omitzero" gorm:"notnull" temporaljson:"created_at,omitzero,omitempty"`
	UpdatedAt   time.Time             `json:"updated_at,omitzero" gorm:"notnull" temporaljson:"updated_at,omitzero,omitempty"`
	DeletedAt   soft_delete.DeletedAt `json:"-" temporaljson:"deleted_at,omitzero,omitempty"`

	OrgID string `json:"org_id,omitzero" gorm:"notnull" swaggerignore:"true" temporaljson:"org_id,omitzero,omitempty"`
	Org   Org    `json:"-" faker:"-" temporaljson:"org,omitzero,omitempty"`

	RunbookConfigID string        `json:"runbook_config_id,omitzero" gorm:"notnull" temporaljson:"runbook_config_id,omitzero,omitempty"`
	RunbookConfig   RunbookConfig `json:"-" temporaljson:"runbook_config,omitzero,omitempty"`

	Idx      int             `json:"idx" gorm:"notnull;default:0" temporaljson:"idx,omitzero,omitempty"`
	Name     string          `json:"name,omitzero" gorm:"notnull" temporaljson:"name,omitzero,omitempty"`
	Type     RunbookStepType `json:"type,omitzero" gorm:"notnull" swaggertype:"string" temporaljson:"type,omitzero,omitempty"`
	Role     string          `json:"role,omitzero" temporaljson:"role,omitzero,omitempty"`
	PlanOnly bool            `json:"plan_only,omitzero" gorm:"default:false" temporaljson:"plan_only,omitzero,omitempty"`

	// deploy / tear-down fields
	ComponentName      string `json:"component_name,omitzero" temporaljson:"component_name,omitzero,omitempty"`
	DeployDependents   bool   `json:"deploy_dependents,omitzero" gorm:"default:false" temporaljson:"deploy_dependents,omitzero,omitempty"`
	TearDownDependents bool   `json:"tear_down_dependents,omitzero" gorm:"default:false" temporaljson:"tear_down_dependents,omitzero,omitempty"`

	// sandbox lifecycle fields
	SkipComponentDeploys bool `json:"skip_component_deploys,omitzero" gorm:"default:false" temporaljson:"skip_component_deploys,omitzero,omitempty"`

	RunLifecycleActions bool `json:"run_lifecycle_actions,omitzero" gorm:"default:false" temporaljson:"run_lifecycle_actions,omitzero,omitempty"`

	// action reference field
	ActionWorkflowID generics.NullString `json:"action_workflow_id,omitzero" swaggertype:"string" temporaljson:"action_workflow_id,omitzero,omitempty"`

	// inline action fields
	Command        string        `json:"command,omitzero" temporaljson:"command,omitzero,omitempty"`
	InlineContents string        `json:"inline_contents,omitzero" temporaljson:"inline_contents,omitzero,omitempty"`
	EnvVars        pgtype.Hstore `json:"env_vars,omitzero" gorm:"type:hstore" swaggertype:"object,string" temporaljson:"env_vars,omitzero,omitempty"`
	Timeout        time.Duration `json:"timeout,omitzero" gorm:"default:0;not null" swaggertype:"primitive,integer" temporaljson:"timeout,omitzero,omitempty"`

	TriggerID   string          `json:"trigger_id,omitzero" temporaljson:"trigger_id,omitzero,omitempty"`
	TriggerName string          `json:"trigger_name,omitzero" temporaljson:"trigger_name,omitzero,omitempty"`
	EventTypes  pq.StringArray  `json:"event_types,omitzero" gorm:"type:text[]" temporaljson:"event_types,omitzero,omitempty"`
	Filters     []TriggerFilter `json:"filters,omitzero" gorm:"serializer:json;type:jsonb" temporaljson:"filters,omitzero,omitempty"`
}

func (r *RunbookStepConfig) BeforeCreate(tx *gorm.DB) error {
	r.ID = domains.NewRunbookStepConfigID()
	r.CreatedByID = createdByIDFromContext(tx.Statement.Context)
	r.OrgID = orgIDFromContext(tx.Statement.Context)
	return nil
}

func (r *RunbookStepConfig) Indexes(db *gorm.DB) []migrations.Index {
	return []migrations.Index{
		{
			Name: indexes.Name(db, &RunbookStepConfig{}, "org_id"),
			Columns: []string{
				"org_id",
			},
		},
		{
			Name: indexes.Name(db, &RunbookStepConfig{}, "runbook_config_id"),
			Columns: []string{
				"runbook_config_id",
			},
		},
	}
}

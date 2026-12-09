package helpers

import (
	"github.com/go-playground/validator/v10"
	"go.opentelemetry.io/otel/metric"
	"go.uber.org/fx"
	"go.uber.org/zap"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/pkg/metrics"
	"github.com/nuonco/nuon/services/ctl-api/internal"
	actionshelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/actions/helpers"
	appshelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/apps/helpers"
	cloudconnectionshelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/cloud-connections/helpers"
	componenthelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/components/helpers"
	runbookshelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/runbooks/helpers"
	runnershelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/runners/helpers"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/blobstore"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/features"
	queueclient "github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/client"
	emitterclient "github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/emitter/client"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/queuenames"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/state"
)

const (
	// InstallWorkflowsQueueName is the queue that orchestrates install workflow execution.
	InstallWorkflowsQueueName = queuenames.InstallWorkflowsQueueName

	// InstallSignalsQueueName is the queue that handles individual install signal execution.
	InstallSignalsQueueName = queuenames.InstallSignalsQueueName

	// InstallApprovalsQueueName isolates approval requests from the signals that await them.
	InstallApprovalsQueueName = queuenames.InstallApprovalsQueueName

	// InstallWorkflowStepGroupsQueueName is the queue that executes workflow step groups.
	InstallWorkflowStepGroupsQueueName = queuenames.InstallWorkflowStepGroupsQueueName

	// InstallWorkflowStepsQueueName is the queue that executes individual workflow steps
	// as their own signals (when steps-workflows feature is enabled).
	InstallWorkflowStepsQueueName = queuenames.InstallWorkflowStepsQueueName

	// InstallStateManagerQueueName is the queue that handles state manager operations
	// (force-regenerate, regenerate, hint) for an install.
	InstallStateManagerQueueName = queuenames.InstallStateManagerQueueName

	// InstallGenerateStepsQueueName is the queue that handles generate-steps signals.
	// Throttled at the same concurrency as workflows to prevent overload.
	InstallGenerateStepsQueueName = queuenames.InstallGenerateStepsQueueName

	// InstallActionWorkflowsQueueName is the queue for action workflow execution.
	// Separate from install-workflows so action runs don't compete with deploys.
	InstallActionWorkflowsQueueName = queuenames.InstallActionWorkflowsQueueName

	// InstallDriftWorkflowsQueueName is the queue for drift scan workflow execution.
	// Separate from install-workflows so drift scans don't compete with deploys.
	InstallDriftWorkflowsQueueName = queuenames.InstallDriftWorkflowsQueueName

	// InstallActionCronSignalsQueueName is the queue for action cron emitter signals.
	// Separate from install-signals so action crons don't compete with other signals.
	InstallActionCronSignalsQueueName = queuenames.InstallActionCronSignalsQueueName

	// InstallComponentHealthQueueName is the queue for the periodic component
	// health evaluator. Its own queue (MaxInFlight 1) so evaluations never
	// overlap and never compete with deploys or other signals.
	InstallComponentHealthQueueName = queuenames.InstallComponentHealthQueueName

	// InstallDriftCronSignalsQueueName is the queue for drift cron emitter signals.
	// Separate from install-signals so drift crons don't compete with other signals
	// and can be routed to the isolated install-crons task queue.
	InstallDriftCronSignalsQueueName = queuenames.InstallDriftCronSignalsQueueName

	InstallRegistryPruneQueueName = queuenames.InstallRegistryPruneQueueName
)

type Params struct {
	fx.In

	V                *validator.Validate
	L                *zap.Logger
	Cfg              *internal.Config
	DB               *gorm.DB `name:"psql"`
	ComponentHelpers *componenthelpers.Helpers
	ActionsHelpers   *actionshelpers.Helpers
	RunbooksHelpers  *runbookshelpers.Helpers
	AppsHelpers      *appshelpers.Helpers
	RunnersHelpers   *runnershelpers.Helpers
	CloudConnections *cloudconnectionshelpers.Helpers `optional:"true"`
	QueueClient      *queueclient.Client
	EmitterClient    *emitterclient.Client
	FeaturesClient   *features.Features
	BlobService      blobstore.Service
	MW               metrics.Writer
	MeterProvider    metric.MeterProvider `optional:"true"`
}

type Helpers struct {
	l                *zap.Logger
	cfg              *internal.Config
	componentHelpers *componenthelpers.Helpers
	runnersHelpers   *runnershelpers.Helpers
	appsHelpers      *appshelpers.Helpers
	actionsHelpers   *actionshelpers.Helpers
	runbooksHelpers  *runbookshelpers.Helpers
	db               *gorm.DB
	queueClient      *queueclient.Client
	emitterClient    *emitterclient.Client
	featuresClient   *features.Features
	blobSvc          blobstore.Service
	mw               metrics.Writer
	stateMetrics     *state.Metrics

	cloudConnectionsHelpers *cloudconnectionshelpers.Helpers
}

func (h *Helpers) WithDB(db *gorm.DB) *Helpers {
	scoped := *h
	scoped.db = db
	return &scoped
}

func New(params Params) *Helpers {
	return &Helpers{
		l:                params.L,
		cfg:              params.Cfg,
		componentHelpers: params.ComponentHelpers,
		runnersHelpers:   params.RunnersHelpers,
		actionsHelpers:   params.ActionsHelpers,
		runbooksHelpers:  params.RunbooksHelpers,
		appsHelpers:      params.AppsHelpers,
		db:               params.DB,
		queueClient:      params.QueueClient,
		emitterClient:    params.EmitterClient,
		featuresClient:   params.FeaturesClient,
		blobSvc:          params.BlobService,
		mw:               params.MW,
		stateMetrics:     state.NewMetrics(params.MeterProvider),

		cloudConnectionsHelpers: params.CloudConnections,
	}
}

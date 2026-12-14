package activities

import (
	"github.com/go-playground/validator/v10"
	"go.opentelemetry.io/otel/metric"
	"go.uber.org/fx"
	"go.uber.org/zap"
	"gorm.io/gorm"

	temporalclient "github.com/nuonco/nuon/pkg/temporal/client"
	"github.com/nuonco/nuon/services/ctl-api/internal"
	actionhelper "github.com/nuonco/nuon/services/ctl-api/internal/app/actions/helpers"
	appshelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/apps/helpers"
	cloudconnectionshelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/cloud-connections/helpers"
	componentshelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/components/helpers"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/installs/helpers"
	orgshelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/orgs/helpers"
	runbookshelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/runbooks/helpers"
	runnershelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/runners/helpers"
	vcshelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/vcs/helpers"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/account"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/audit"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/blobstore"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/features"
	flowclient "github.com/nuonco/nuon/services/ctl-api/internal/pkg/flow/client"
	queueclient "github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/client"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/secretsmanager"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/stacks/cloudformation"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/state"
	statusactivities "github.com/nuonco/nuon/services/ctl-api/internal/pkg/workflows/status/activities"
)

type Params struct {
	fx.In

	V                       *validator.Validate
	DB                      *gorm.DB `name:"psql"`
	CHDB                    *gorm.DB `name:"ch"`
	AppsHelpers             *appshelpers.Helpers
	CloudConnectionsHelpers *cloudconnectionshelpers.Helpers
	ComponentsHelpers       *componentshelpers.Helpers
	RunnersHelpers          *runnershelpers.Helpers
	OrgsHelpers             *orgshelpers.Helpers
	VCSHelpers              *vcshelpers.Helpers
	Helpers                 *helpers.Helpers
	ActionHelpers           *actionhelper.Helpers
	RunbooksHelpers         *runbookshelpers.Helpers
	AcctClient              *account.Client
	AuthzClient             *authz.Client
	Cfg                     *internal.Config
	CFTemplates             *cloudformation.Templates
	BlobService             blobstore.Service
	Features                *features.Features
	L                       *zap.Logger
	Audit                   *audit.Emitter
	AccountsHelpers         *account.Client
	TClient                 temporalclient.Client
	SecretsService          secretsmanager.Service
	StatusActivities        *statusactivities.Activities
	QueueClient             *queueclient.Client
	FlowsClient             *flowclient.Client   `optional:"true"`
	MeterProvider           metric.MeterProvider `optional:"true"`
}

type Activities struct {
	v                       *validator.Validate
	db                      *gorm.DB
	chDB                    *gorm.DB
	cfg                     *internal.Config
	cfTemplates             *cloudformation.Templates
	blobSvc                 blobstore.Service
	appsHelpers             *appshelpers.Helpers
	cloudConnectionsHelpers *cloudconnectionshelpers.Helpers
	componentsHelpers       *componentshelpers.Helpers
	runnersHelpers          *runnershelpers.Helpers
	orgsHelpers             *orgshelpers.Helpers
	helpers                 *helpers.Helpers
	actionHelpers           *actionhelper.Helpers
	runbooksHelpers         *runbookshelpers.Helpers
	acctClient              *account.Client
	authzClient             *authz.Client
	vcsHelpers              *vcshelpers.Helpers
	features                *features.Features
	l                       *zap.Logger
	audit                   *audit.Emitter
	accountsHelpers         *account.Client
	tClient                 temporalclient.Client
	secretsSvc              secretsmanager.Service
	statusActivities        *statusactivities.Activities
	queueClient             *queueclient.Client
	flowsClient             *flowclient.Client
	stateMetrics            *state.Metrics
	healthMetrics           *componentHealthEvaluationMetrics
}

func New(params Params) *Activities {
	return &Activities{
		db:                      params.DB,
		chDB:                    params.CHDB,
		v:                       params.V,
		cfg:                     params.Cfg,
		cfTemplates:             params.CFTemplates,
		blobSvc:                 params.BlobService,
		appsHelpers:             params.AppsHelpers,
		cloudConnectionsHelpers: params.CloudConnectionsHelpers,
		runnersHelpers:          params.RunnersHelpers,
		orgsHelpers:             params.OrgsHelpers,
		actionHelpers:           params.ActionHelpers,
		runbooksHelpers:         params.RunbooksHelpers,
		helpers:                 params.Helpers,
		acctClient:              params.AcctClient,
		authzClient:             params.AuthzClient,
		vcsHelpers:              params.VCSHelpers,
		componentsHelpers:       params.ComponentsHelpers,
		features:                params.Features,
		l:                       params.L,
		audit:                   params.Audit,
		accountsHelpers:         params.AccountsHelpers,
		tClient:                 params.TClient,
		secretsSvc:              params.SecretsService,
		statusActivities:        params.StatusActivities,
		queueClient:             params.QueueClient,
		flowsClient:             params.FlowsClient,
		stateMetrics:            state.NewMetrics(params.MeterProvider),
		healthMetrics:           newComponentHealthEvaluationMetrics(params.MeterProvider),
	}
}

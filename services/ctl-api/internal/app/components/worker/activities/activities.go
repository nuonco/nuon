package activities

import (
	"github.com/go-playground/validator/v10"
	"go.uber.org/fx"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/services/ctl-api/internal"
	appshelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/apps/helpers"
	cloudconnectionshelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/cloud-connections/helpers"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/components/helpers"
	runnerhelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/runners/helpers"
	vcshelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/vcs/helpers"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/account"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/features"
	queueclient "github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/client"
)

type Params struct {
	fx.In

	V                       *validator.Validate
	DB                      *gorm.DB `name:"psql"`
	Helpers                 *helpers.Helpers
	AppsHelpers             *appshelpers.Helpers
	RunnerHelpers           *runnerhelpers.Helpers
	VCSHelpers              *vcshelpers.Helpers
	AcctClient              *account.Client
	AuthzClient             *authz.Client
	Cfg                     *internal.Config
	Features                *features.Features
	QueueClient             *queueclient.Client
	CloudConnectionsHelpers *cloudconnectionshelpers.Helpers
}

type Activities struct {
	v                       *validator.Validate
	db                      *gorm.DB
	helpers                 *helpers.Helpers
	appsHelpers             *appshelpers.Helpers
	runnersHelpers          *runnerhelpers.Helpers
	vcsHelpers              *vcshelpers.Helpers
	acctClient              *account.Client
	authzClient             *authz.Client
	cfg                     *internal.Config
	features                *features.Features
	queueClient             *queueclient.Client
	cloudConnectionsHelpers *cloudconnectionshelpers.Helpers
}

func New(params Params) *Activities {
	return &Activities{
		v:                       params.V,
		cfg:                     params.Cfg,
		db:                      params.DB,
		helpers:                 params.Helpers,
		appsHelpers:             params.AppsHelpers,
		runnersHelpers:          params.RunnerHelpers,
		vcsHelpers:              params.VCSHelpers,
		acctClient:              params.AcctClient,
		authzClient:             params.AuthzClient,
		features:                params.Features,
		queueClient:             params.QueueClient,
		cloudConnectionsHelpers: params.CloudConnectionsHelpers,
	}
}

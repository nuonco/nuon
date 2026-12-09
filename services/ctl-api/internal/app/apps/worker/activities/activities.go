package activities

import (
	"github.com/go-playground/validator/v10"
	"go.uber.org/fx"
	"gorm.io/gorm"

	temporalclient "github.com/nuonco/nuon/pkg/temporal/client"

	"github.com/nuonco/nuon/services/ctl-api/internal"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/apps/helpers"
	cloudconnectionshelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/cloud-connections/helpers"
	installshelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/installs/helpers"
	runbookshelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/runbooks/helpers"
)

type Params struct {
	fx.In

	V                     *validator.Validate
	Helpers               *helpers.Helpers
	DB                    *gorm.DB `name:"psql"`
	Cfg                   *internal.Config
	RunbooksHelpers       *runbookshelpers.Helpers
	CloudConnectionHelper *cloudconnectionshelpers.Helpers
	InstallHelpers        *installshelpers.Helpers
	TClient               temporalclient.Client
}

type Activities struct {
	v                      *validator.Validate
	db                     *gorm.DB
	helpers                *helpers.Helpers
	cfg                    *internal.Config
	runbooksHelpers        *runbookshelpers.Helpers
	cloudConnectionHelpers *cloudconnectionshelpers.Helpers
	installHelpers         *installshelpers.Helpers
	tClient                temporalclient.Client
}

func New(params Params) (*Activities, error) {
	return &Activities{
		v:                      params.V,
		db:                     params.DB,
		helpers:                params.Helpers,
		cfg:                    params.Cfg,
		runbooksHelpers:        params.RunbooksHelpers,
		cloudConnectionHelpers: params.CloudConnectionHelper,
		installHelpers:         params.InstallHelpers,
		tClient:                params.TClient,
	}, nil
}

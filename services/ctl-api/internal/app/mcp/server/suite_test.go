package server

import (
	"testing"

	"github.com/stretchr/testify/suite"
	"go.uber.org/fx"
	"go.uber.org/fx/fxtest"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/pkg/metrics"
	temporalclient "github.com/nuonco/nuon/pkg/temporal/client"
	"github.com/nuonco/nuon/services/ctl-api/internal"
	"github.com/nuonco/nuon/services/ctl-api/internal/adminops"
	accountshelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/accounts/helpers"
	actionservice "github.com/nuonco/nuon/services/ctl-api/internal/app/actions/service"
	bundleservice "github.com/nuonco/nuon/services/ctl-api/internal/app/appbundles/service"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/appbundles/transport"
	appservice "github.com/nuonco/nuon/services/ctl-api/internal/app/apps/service"
	cloudhelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/cloud-connections/helpers"
	componentservice "github.com/nuonco/nuon/services/ctl-api/internal/app/components/service"
	generalservice "github.com/nuonco/nuon/services/ctl-api/internal/app/general/service"
	installservice "github.com/nuonco/nuon/services/ctl-api/internal/app/installs/service"
	notebookclient "github.com/nuonco/nuon/services/ctl-api/internal/app/notebooks/client"
	notebookservice "github.com/nuonco/nuon/services/ctl-api/internal/app/notebooks/service"
	orgservice "github.com/nuonco/nuon/services/ctl-api/internal/app/orgs/service"
	reportservice "github.com/nuonco/nuon/services/ctl-api/internal/app/policy_reports/service"
	queueservice "github.com/nuonco/nuon/services/ctl-api/internal/app/queues/service"
	runbookservice "github.com/nuonco/nuon/services/ctl-api/internal/app/runbooks/service"
	runnerservice "github.com/nuonco/nuon/services/ctl-api/internal/app/runners/service"
	stackservice "github.com/nuonco/nuon/services/ctl-api/internal/app/stacks/service"
	triggerservice "github.com/nuonco/nuon/services/ctl-api/internal/app/triggers/service"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/account"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/api"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/heartbeater"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/kafka"
	sharedactivities "github.com/nuonco/nuon/services/ctl-api/internal/pkg/workflows/activities"
	"github.com/nuonco/nuon/services/ctl-api/tests"
	"github.com/nuonco/nuon/services/ctl-api/tests/testseed"
)

type MCPTestDeps struct {
	fx.In
	DB              *gorm.DB `name:"psql"`
	CHDB            *gorm.DB `name:"ch"`
	Cfg             *internal.Config
	MW              metrics.Writer
	Account         *account.Client
	AccountsHelpers *accountshelpers.Helpers
	Authz           *authz.Client
	Seeder          *testseed.Seeder
	TC              temporalclient.Client
	Orgs            api.Service `name:"org_service"`
	Apps            api.Service `name:"app_service"`
	Components      api.Service `name:"component_service"`
	Installs        api.Service `name:"install_service"`
	Actions         api.Service `name:"action_service"`
	Runbooks        api.Service `name:"runbook_service"`
	Notebooks       api.Service `name:"notebook_service"`
	Runners         api.Service `name:"runner_service"`
	Stacks          api.Service `name:"stack_service"`
	Queues          api.Service `name:"queue_service"`
	Reports         api.Service `name:"report_service"`
	Bundles         api.Service `name:"bundle_service"`
	Triggers        api.Service `name:"trigger_service"`
	General         api.Service `name:"general_service"`
}

type MCPTestSuite struct {
	tests.BaseDBTestSuite
	app  *fxtest.App
	deps MCPTestDeps
}

func TestMCPSuite(t *testing.T) {
	tests.SkipIfNotIntegration(t)
	suite.Run(t, new(MCPTestSuite))
}

func (s *MCPTestSuite) SetupSuite() {
	s.BaseDBTestSuite.SetupSuite()
	options := append(tests.CtlApiFXOptions(s.T()),
		fx.Provide(adminops.New),
		fx.Provide(fx.Annotate(triggerservice.New, fx.As(new(api.Service)), fx.ResultTags(`name:"trigger_service"`))),
		fx.Provide(fx.Annotate(generalservice.New, fx.As(new(api.Service)), fx.ResultTags(`name:"general_service"`))),
		fx.Provide(cloudhelpers.New),
		fx.Provide(notebookclient.New),
		fx.Provide(runnerservice.NewRunnerHeartbeatCache, runnerservice.NewRunnerJobWakeRegistry, heartbeater.New, kafka.New),
		fx.Provide(transport.NewStore),
		fx.Provide(fx.Annotate(runnerservice.New, fx.As(new(api.Service)), fx.ResultTags(`name:"runner_service"`))),
		fx.Provide(fx.Annotate(stackservice.New, fx.As(new(api.Service)), fx.ResultTags(`name:"stack_service"`))),
		fx.Provide(fx.Annotate(queueservice.New, fx.As(new(api.Service)), fx.ResultTags(`name:"queue_service"`))),
		fx.Provide(fx.Annotate(reportservice.New, fx.As(new(api.Service)), fx.ResultTags(`name:"report_service"`))),
		fx.Provide(fx.Annotate(bundleservice.New, fx.As(new(api.Service)), fx.ResultTags(`name:"bundle_service"`))),
		fx.Supply(&sharedactivities.Activities{}),
		fx.Provide(fx.Annotate(actionservice.New, fx.As(new(api.Service)), fx.ResultTags(`name:"action_service"`))),
		fx.Provide(fx.Annotate(runbookservice.New, fx.As(new(api.Service)), fx.ResultTags(`name:"runbook_service"`))),
		fx.Provide(fx.Annotate(notebookservice.New, fx.As(new(api.Service)), fx.ResultTags(`name:"notebook_service"`))),
		fx.Provide(fx.Annotate(installservice.New, fx.As(new(api.Service)), fx.ResultTags(`name:"install_service"`))),
		fx.Provide(fx.Annotate(appservice.New, fx.As(new(api.Service)), fx.ResultTags(`name:"app_service"`))),
		fx.Provide(fx.Annotate(componentservice.New, fx.As(new(api.Service)), fx.ResultTags(`name:"component_service"`))),
		fx.Provide(fx.Annotate(orgservice.New, fx.As(new(api.Service)), fx.ResultTags(`name:"org_service"`))), fx.Populate(&s.deps))
	s.app = fxtest.New(s.T(), options...)
	s.app.RequireStart()
	s.SetDB(s.deps.DB)
}

func (s *MCPTestSuite) TearDownSuite() { s.app.RequireStop() }

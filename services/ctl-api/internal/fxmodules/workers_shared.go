package fxmodules

import (
	"go.uber.org/fx"

	"github.com/nuonco/nuon/services/ctl-api/internal/app/installs/helpers/syncstatus"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/installs/releasedrunbooks"
	"github.com/nuonco/nuon/services/ctl-api/internal/interceptors"
	cctxinterceptor "github.com/nuonco/nuon/services/ctl-api/internal/interceptors/cctx"
	metricsinterceptor "github.com/nuonco/nuon/services/ctl-api/internal/interceptors/metrics"
	validateinterceptor "github.com/nuonco/nuon/services/ctl-api/internal/interceptors/validate"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/flow/signals/workflowstepawaitingretry"
	queue "github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue"
	queueactivities "github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/activities"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/emitter"
	emitteractivities "github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/emitter/activities"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/enqueuer"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/handler"
	handleractivities "github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/handler/activities"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/signal"
	signalhooks "github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/signal/hooks"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/workflows"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/workflows/controlplanejob"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/workflows/job"
	jobactivities "github.com/nuonco/nuon/services/ctl-api/internal/pkg/workflows/job/activities"
	statusactivities "github.com/nuonco/nuon/services/ctl-api/internal/pkg/workflows/status/activities"
	workflowsflow "github.com/nuonco/nuon/services/ctl-api/internal/pkg/workflows/workflow"
	flowactivities "github.com/nuonco/nuon/services/ctl-api/internal/pkg/workflows/workflow/activities"

	// Register signal types in catalog (blank imports trigger init())
	_ "github.com/nuonco/nuon/services/ctl-api/internal/app/apps/signals/branches/run"
	_ "github.com/nuonco/nuon/services/ctl-api/internal/app/onboarding/signals/create_app"
	_ "github.com/nuonco/nuon/services/ctl-api/internal/app/onboarding/signals/create_install"
	_ "github.com/nuonco/nuon/services/ctl-api/internal/app/onboarding/signals/create_org"

	onboardingactivities "github.com/nuonco/nuon/services/ctl-api/internal/app/onboarding/signals/activities"

	// Register install queue signals
	_ "github.com/nuonco/nuon/services/ctl-api/internal/app/accounts/signals/credentialcleanup"
	_ "github.com/nuonco/nuon/services/ctl-api/internal/app/installs/signals/awsmarketplaceagreementcheck"
	_ "github.com/nuonco/nuon/services/ctl-api/internal/app/installs/signals/awsmarketplacegrace"
	_ "github.com/nuonco/nuon/services/ctl-api/internal/app/installs/signals/generateworkflowsteps"
	_ "github.com/nuonco/nuon/services/ctl-api/internal/app/installs/signals/state/statepartialgenerate"
	_ "github.com/nuonco/nuon/services/ctl-api/internal/app/installs/signals/tokencleanup"
	_ "github.com/nuonco/nuon/services/ctl-api/internal/app/runners/signals/jobcompleted"
	_ "github.com/nuonco/nuon/services/ctl-api/internal/pkg/flow/signals/executeflow"

	// Register notebook queue signals
	_ "github.com/nuonco/nuon/services/ctl-api/internal/app/notebooks/signals/start"

	// Register workflow step generators
	_ "github.com/nuonco/nuon/services/ctl-api/internal/pkg/flow/allgenerators"

	// Register VCS queue signals
	_ "github.com/nuonco/nuon/services/ctl-api/internal/app/vcs/signals/healthcheck"
	_ "github.com/nuonco/nuon/services/ctl-api/internal/app/vcs/signals/webhook_subscription"
)

// WorkerInterceptorsModule provides interceptors for temporal workers.
var WorkerInterceptorsModule = fx.Module("worker-interceptors",
	fx.Provide(interceptors.AsInterceptor(cctxinterceptor.New)),
	fx.Provide(interceptors.AsInterceptor(metricsinterceptor.New)),
	fx.Provide(interceptors.AsInterceptor(validateinterceptor.New)),
)

// SharedWorkflowsModule provides shared workflow activities and workflows
// used across multiple worker namespaces.
var SharedWorkflowsModule = fx.Module("shared-workflows",
	fx.Provide(signal.AsSignalLifecycleHook(signalhooks.NewWebhookSignalLifecycleHook)),
	fx.Provide(signal.AsSignalLifecycleHook(signalhooks.NewSlackSignalLifecycleHook)),
	fx.Provide(signal.AsSignalLifecycleHook(signalhooks.NewTelemetrySignalLifecycleHook)),
	fx.Provide(signal.AsSignalLifecycleHook(syncstatus.NewFollowUpHook)),
	fx.Provide(signal.NewSignalLifecycleActivities),

	fx.Provide(jobactivities.New),
	fx.Provide(flowactivities.New),
	fx.Provide(queueactivities.New),
	fx.Provide(handleractivities.New),
	fx.Provide(emitteractivities.New),
	fx.Provide(statusactivities.New),
	fx.Provide(workflowstepawaitingretry.NewNotifier),
	fx.Provide(releasedrunbooks.NewNotifier),
	fx.Provide(controlplanejob.NewActivities),
	fx.Provide(onboardingactivities.New),

	// workflows
	fx.Provide(job.New),
	fx.Provide(controlplanejob.NewWorkflows),
	fx.Provide(workflowsflow.New),
	fx.Provide(workflows.NewActivities),
	fx.Provide(workflows.NewWorkflows),
	fx.Provide(queue.NewWorkflows),
	fx.Provide(handler.NewWorkflows),
	fx.Provide(emitter.NewWorkflows),
	fx.Provide(enqueuer.NewWorkflows),
)

package testworker

import (
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/go-playground/validator/v10"
	"github.com/google/go-github/v50/github"
	"go.uber.org/fx"
	"go.uber.org/fx/fxtest"
	"go.uber.org/zap"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/pkg/filecache"
	pkgkafka "github.com/nuonco/nuon/pkg/kafka"
	pkgmetrics "github.com/nuonco/nuon/pkg/metrics"
	temporalclient "github.com/nuonco/nuon/pkg/temporal/client"
	"github.com/nuonco/nuon/pkg/workflows/worker"
	"github.com/nuonco/nuon/services/ctl-api/internal"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	appshelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/apps/helpers"
	cloudconnectionshelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/cloud-connections/helpers"
	orgshelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/orgs/helpers"
	runnershelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/runners/helpers"
	vcshelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/vcs/helpers"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/account"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/analytics"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/blobstore"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/callback"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx/propagator"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/ch"
	dblog "github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/log"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/plugins/querycollector"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/psql"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/features"
	flowclient "github.com/nuonco/nuon/services/ctl-api/internal/pkg/flow/client"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/flow/signals/executeworkflowstep"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/flow/testworker/seed"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/log"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/loops"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/metrics"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/notifications"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue"
	queueactivities "github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/activities"
	queueclient "github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/client"
	emitteractivities "github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/emitter/activities"
	emitterclient "github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/emitter/client"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/enqueuer"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/handler"
	handleractivities "github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/handler/activities"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/signal"
	signaldb "github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/signal/db"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/slack/autolink"
	slackclient "github.com/nuonco/nuon/services/ctl-api/internal/pkg/slack/client"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/stacks/cloudformation"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/telemetry"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/temporal"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/temporal/dataconverter"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/temporal/dataconverter/blob"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/temporal/dataconverter/gzip"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/temporal/dataconverter/largepayload"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/workflows"
	sharedactivities "github.com/nuonco/nuon/services/ctl-api/internal/pkg/workflows/activities"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/workflows/controlplanejob"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/workflows/job"
	jobactivities "github.com/nuonco/nuon/services/ctl-api/internal/pkg/workflows/job/activities"
	statusactivities "github.com/nuonco/nuon/services/ctl-api/internal/pkg/workflows/status/activities"
	workflowactivities "github.com/nuonco/nuon/services/ctl-api/internal/pkg/workflows/workflow/activities"

	// Import all signals to trigger catalog registration
	_ "github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/catalog/allsignals"
)

type TestService struct {
	fx.In

	DB          *gorm.DB `name:"psql"`
	V           *validator.Validate
	L           *zap.Logger
	Seed        *seed.Seeder
	QueueClient *queueclient.Client
	FlowClient  *flowclient.Client
	TClient     temporalclient.Client
	Activities  *workflows.Activities
}

// FlowTestSuite is one test case's handle on the shared app. Each case gets
// its own value with its own *testing.T, so per-case state (queue cache,
// phase ledger) needs no locking. The old testify suite.Suite embed could not
// host t.Parallel() tests — testify replaces its shared T between methods and
// runs suite teardown before parked parallel children resume.
type FlowTestSuite struct {
	t *testing.T

	service TestService

	queueCache map[string]*app.Queue

	ledgerStart time.Time
	ledgerMark  time.Time
	ledgerOn    bool
}

func (e *FlowTestSuite) T() *testing.T { return e.t }

func TestSuite(t *testing.T) {
	if os.Getenv("INTEGRATION") != "true" {
		t.Skip("INTEGRATION is not set, skipping")
		return
	}

	service := startFlowApp(t)

	// Discover Test* methods by reflection like testify did: signature
	// func(*FlowTestSuite), alphabetical order, names preserved as
	// TestSuite/<Method> so -run/-skip filters keep working.
	typ := reflect.TypeOf(&FlowTestSuite{})
	for i := 0; i < typ.NumMethod(); i++ {
		m := typ.Method(i)
		if !strings.HasPrefix(m.Name, "Test") {
			continue
		}
		if m.Type.NumIn() != 1 || m.Type.In(0) != typ || m.Type.NumOut() != 0 {
			continue
		}
		run := m.Func.Interface().(func(*FlowTestSuite))
		t.Run(m.Name, func(t *testing.T) {
			t.Parallel()
			e := &FlowTestSuite{t: t, service: service, queueCache: map[string]*app.Queue{}}
			run(e)
		})
	}
}

// startFlowApp boots the fx app and Temporal worker once for the whole suite.
// The app stops via parent t.Cleanup: a parent's deferred call runs before its
// parked parallel children resume, but cleanup runs after they all finish.
func startFlowApp(t *testing.T) TestService {
	// Shrink the abandoned-wait ceiling so approval/park expiry paths fire in
	// test time instead of 3 days. Read at workflow runtime, so setting it
	// before the worker boots covers every flow the suite starts.
	callback.MaxWaitCeiling = 5 * time.Second
	handler.DrainTimeout = 5 * time.Second

	// Shrink the step-handler cache window: assertTemporalDrained waits for
	// handlers to close, so the production 5s window is a flat 5s tax on every
	// drain-asserting test. No flow test depends on the reuse window.
	executeworkflowstep.CacheWindow = 500 * time.Millisecond

	registerTestGeneratorOwnerTypes()

	var service TestService
	app := fxtest.New(
		t,
		fx.Provide(internal.NewConfig),
		fx.Provide(fx.Annotate(newBoundaryInterceptor, fx.ResultTags(`group:"interceptors"`))),

		// infrastructure
		fx.Provide(telemetry.NewConfig),
		fx.Provide(log.New),
		fx.Provide(dblog.New),
		fx.Provide(loops.New),
		fx.Provide(func() *github.Client { return github.NewClient(nil) }),
		fx.Provide(metrics.New),
		fx.Provide(propagator.New),
		fx.Provide(func(cfg *internal.Config) *querycollector.Collector {
			if cfg.DebugEnableQueryCollector {
				return querycollector.NewCollector(5000)
			}
			return nil
		}),
		fx.Provide(psql.AsPSQL(psql.New)),
		fx.Provide(ch.AsCH(ch.New)),

		fx.Provide(blobstore.NewService),
		fx.Provide(func(cfg *internal.Config, l *zap.Logger) *filecache.FileCache {
			cache, err := filecache.New(filecache.Options{
				Dir:      cfg.TemporalBlobCacheDir,
				MaxCount: cfg.TemporalBlobCacheMaxCount,
				MaxBytes: int64(cfg.TemporalBlobCacheMaxSizeMB) * 1024 * 1024,
			})
			if err != nil {
				l.Warn("failed to create blob cache, caching disabled", zap.Error(err))
				return nil
			}
			return cache
		}),
		fx.Provide(gzip.AsGzip(gzip.New)),
		fx.Provide(largepayload.AsLargePayload(largepayload.New)),
		fx.Provide(blob.AsBlob(blob.New)),
		fx.Provide(dataconverter.New),
		fx.Provide(temporal.New),
		fx.Provide(validator.New),
		fx.Provide(notifications.New),
		fx.Provide(authz.New),
		fx.Provide(features.New),
		fx.Provide(account.New),
		fx.Provide(analytics.New),
		fx.Provide(analytics.NewTemporal),
		fx.Provide(cloudformation.NewTemplates),
		fx.Provide(func(l *zap.Logger, mw pkgmetrics.Writer) *pkgkafka.Producer {
			return pkgkafka.DisabledProducer(l, mw)
		}),

		// helpers (needed by workflowactivities)
		fx.Provide(emitterclient.New),
		fx.Provide(vcshelpers.New),
		fx.Provide(appshelpers.New),
		fx.Provide(func() *slackclient.Client { return slackclient.New() }),
		fx.Provide(autolink.New),
		fx.Provide(runnershelpers.New),
		fx.Provide(orgshelpers.New),
		fx.Provide(cloudconnectionshelpers.New),

		// all activity providers
		fx.Provide(statusactivities.New),
		fx.Provide(job.New),
		fx.Provide(signaldb.NewPayloadConverter),
		fx.Provide(workflowactivities.New),
		fx.Provide(jobactivities.New),
		fx.Provide(emitteractivities.New),
		fx.Provide(signal.NewSignalLifecycleActivities),
		fx.Provide(queueactivities.New),
		fx.Provide(controlplanejob.NewActivities),
		fx.Provide(enqueuer.New),
		fx.Provide(handleractivities.New),
		fx.Provide(queueclient.New),

		// shared activities aggregation (registers all activities)
		fx.Provide(sharedactivities.New),
		fx.Provide(workflows.NewActivities),

		// test dependencies
		fx.Provide(seed.New),
		fx.Provide(flowclient.New),

		// queue + handler workflows
		fx.Provide(queue.NewWorkflows),
		fx.Provide(handler.NewWorkflows),

		// start the test worker
		fx.Provide(worker.AsWorker(New)),

		// invokers
		fx.Invoke(db.DBGroupParam(func([]*gorm.DB) {})),
		fx.Invoke(cleanupStaleWorkflows),
		fx.Invoke(worker.WithWorkers(func([]worker.Worker) {})),

		fx.Populate(&service),
	)

	app.RequireStart()
	return service
}

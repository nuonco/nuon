package monitor

import (
	"context"
	"time"

	"github.com/sourcegraph/conc"
	"go.uber.org/fx"
	"go.uber.org/zap"

	nuonrunner "github.com/nuonco/nuon/sdks/nuon-runner-go"

	"github.com/nuonco/nuon/pkg/metrics"
	runnerconfig "github.com/nuonco/nuon/pkg/runner/config"
	"github.com/nuonco/nuon/pkg/runner/settings"
)

type Params struct {
	fx.In

	APIClient nuonrunner.Client
	Cfg       *runnerconfig.Config
	L         *zap.Logger `name:"system"`
	LC        fx.Lifecycle
	Settings  *settings.Settings
	MW        metrics.Writer
	Process   string `name:"process" optional:"true"`
}

type Monitor struct {
	settings  *settings.Settings
	apiClient nuonrunner.Client
	l         *zap.Logger
	process   string

	// internal state
	ctx      context.Context
	cancelFn func()
	wg       *conc.WaitGroup
	startTS  time.Time
	mw       metrics.Writer

	docker               dockerFn
	lastRunnerImagePrune time.Time
}

func New(params Params) (*Monitor, error) {
	ctx := context.Background()
	ctx, cancelFn := context.WithCancel(ctx)

	hb := &Monitor{
		settings:  params.Settings,
		l:         params.L,
		process:   params.Process,
		wg:        conc.NewWaitGroup(),
		startTS:   time.Now(),
		apiClient: params.APIClient,
		ctx:       ctx,
		cancelFn:  cancelFn,
		mw:        params.MW,
		docker:    execDocker,
	}

	params.LC.Append(hb.LifecycleHook())
	return hb, nil
}

package telemetry

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.uber.org/fx/fxtest"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"

	"github.com/nuonco/nuon/services/ctl-api/internal"
)

func TestLifecycleLogCoreShutdownIgnoresUnreachableCollector(t *testing.T) {
	lc := fxtest.NewLifecycle(t)
	cfg, err := NewConfig(&internal.Config{OTELExporterOTLPEndpoint: closedEndpoint(t)})
	require.NoError(t, err)
	core, err := NewLifecycleLogCore(lc, cfg)
	require.NoError(t, err)
	lc.RequireStart()
	entry := zapcore.Entry{Level: zapcore.InfoLevel, Time: time.Now(), Message: "flow telemetry"}
	checked := core.Check(entry, nil)
	require.NotNil(t, checked)
	checked.Write(zap.String("flow_event", "workflow.started"), zap.String("workflow_id", "wf-test"))
	started := time.Now()
	require.NoError(t, lc.Stop(context.Background()))
	require.Less(t, time.Since(started), 6*time.Second)
}

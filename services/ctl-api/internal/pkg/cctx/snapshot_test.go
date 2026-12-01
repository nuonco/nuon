package cctx_test

import (
	"context"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel/trace"

	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx/keys"
)

func TestSnapshot(t *testing.T) {
	for name, tc := range map[string]struct {
		ginContext bool
		fallback   bool
		cancelable bool
	}{
		"Gin without request fallback": {ginContext: true},
		"Gin with request fallback":    {ginContext: true, fallback: true, cancelable: true},
		"ordinary context":             {cancelable: true},
	} {
		t.Run(name, func(t *testing.T) {
			deadline := time.Now().Add(time.Hour)
			requestCtx, cancel := context.WithDeadline(context.Background(), deadline)
			defer cancel()
			span := trace.NewSpanContext(trace.SpanContextConfig{TraceID: trace.TraceID{1}, SpanID: trace.SpanID{2}})
			requestCtx = trace.ContextWithSpanContext(requestCtx, span)
			metric := &cctx.MetricContext{Endpoint: "/v1/example", Method: "POST"}
			values := map[string]any{
				keys.AccountIDCtxKey: "account-example",
				keys.OrgIDCtxKey:     "org-example",
				keys.TraceIDCtxKey:   "trace-example",
				keys.MetricsKey:      metric,
			}
			var input context.Context = requestCtx
			var gc *gin.Context
			if tc.ginContext {
				var engine *gin.Engine
				gc, engine = gin.CreateTestContext(httptest.NewRecorder())
				engine.ContextWithFallback = tc.fallback
				gc.Request = httptest.NewRequest("POST", "/v1/example", nil).WithContext(requestCtx)
				for key, value := range values {
					gc.Set(key, value)
				}
				input = gc
			} else {
				for key, value := range values {
					input = context.WithValue(input, key, value)
				}
			}

			snapshot := cctx.Snapshot(input)
			if gc != nil {
				for key := range values {
					gc.Set(key, nil)
				}
			}
			cancel()

			actualDeadline, hasDeadline := snapshot.Deadline()
			if tc.cancelable {
				require.ErrorIs(t, snapshot.Err(), context.Canceled)
				require.True(t, hasDeadline)
				require.Equal(t, deadline, actualDeadline)
				select {
				case <-snapshot.Done():
				default:
					t.Fatal("snapshot did not propagate cancellation")
				}
			} else {
				require.NoError(t, snapshot.Err())
				require.Nil(t, snapshot.Done())
				require.False(t, hasDeadline)
			}
			accountID, err := cctx.AccountIDFromContext(snapshot)
			require.NoError(t, err)
			require.Equal(t, "account-example", accountID)
			orgID, err := cctx.OrgIDFromContext(snapshot)
			require.NoError(t, err)
			require.Equal(t, "org-example", orgID)
			require.Equal(t, "trace-example", cctx.TraceIDFromContext(snapshot))
			actualMetric, err := cctx.MetricsContextFromGinContext(snapshot)
			require.NoError(t, err)
			require.Equal(t, metric, actualMetric)
			require.True(t, trace.SpanContextFromContext(snapshot).Equal(span))
		})
	}
}

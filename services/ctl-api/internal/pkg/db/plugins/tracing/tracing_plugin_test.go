package tracing

import (
	"context"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/callbacks"

	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/routing"
)

func TestQuerySpanParent(t *testing.T) {
	for name, tc := range map[string]struct {
		wrap        func(*gin.Context) context.Context
		application bool
	}{
		"request context": {wrap: func(c *gin.Context) context.Context { return c.Request.Context() }},
		"gin context":     {wrap: func(c *gin.Context) context.Context { return c }},
		"routing wrapper": {wrap: func(c *gin.Context) context.Context { return routing.WithoutReplica(c) }},
		"existing application span": {
			wrap: func(c *gin.Context) context.Context { return routing.WithoutReplica(c) }, application: true,
		},
	} {
		t.Run(name, func(t *testing.T) {
			recorder := tracetest.NewSpanRecorder()
			provider := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder))
			t.Cleanup(func() { require.NoError(t, provider.Shutdown(context.Background())) })
			tracer := provider.Tracer("test")
			requestCtx, requestSpan := tracer.Start(context.Background(), "request")
			defer requestSpan.End()
			c, engine := gin.CreateTestContext(httptest.NewRecorder())
			engine.ContextWithFallback = false
			c.Request = httptest.NewRequest("GET", "/apps", nil).WithContext(requestCtx)
			ctx := tc.wrap(c)
			parent := requestSpan.SpanContext()
			if tc.application {
				_, applicationSpan := tracer.Start(requestCtx, "application")
				defer applicationSpan.End()
				ctx = trace.ContextWithSpan(ctx, applicationSpan)
				parent = applicationSpan.SpanContext()
			}
			db, err := gorm.Open(postgres.Open("host=127.0.0.1 user=test dbname=test"), &gorm.Config{
				DisableAutomaticPing: true,
			})
			require.NoError(t, err)
			require.NoError(t, db.Callback().Query().Replace("gorm:query", callbacks.BuildQuerySQL))
			sqlDB, err := db.DB()
			require.NoError(t, err)
			t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })
			plugin := NewTracingPlugin("psql")
			plugin.tracer = tracer
			require.NoError(t, db.Use(plugin))
			var rows []struct{ ID string }
			require.NoError(t, db.WithContext(ctx).Table("apps").Find(&rows).Error)
			spans := recorder.Ended()
			require.Len(t, spans, 2)
			statement, query := spans[0], spans[1]
			require.Equal(t, "gorm.query", query.Name())
			require.Equal(t, parent.TraceID(), query.SpanContext().TraceID())
			require.Equal(t, parent.SpanID(), query.Parent().SpanID())
			require.Equal(t, "gorm.query.statement", statement.Name())
			require.Equal(t, query.SpanContext().SpanID(), statement.Parent().SpanID())
		})
	}
}

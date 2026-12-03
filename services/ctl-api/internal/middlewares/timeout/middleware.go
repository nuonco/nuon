package timeout

import (
	"time"

	"github.com/gin-gonic/gin"
	"go.uber.org/fx"
	"go.uber.org/zap"

	"github.com/nuonco/nuon/services/ctl-api/internal"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
)

type middleware struct {
	l   *zap.Logger
	cfg *internal.Config
}

func (m *middleware) Name() string {
	return "timeout"
}

// Handler returns a Gin middleware that monitors request duration.
// If a request takes longer than the configured duration, it will log an error
// but will NOT cancel the request.
func (m *middleware) Handler() gin.HandlerFunc {
	return func(c *gin.Context) {
		logger := cctx.GetLogger(c, m.l)
		path, method := c.Request.URL.Path, c.Request.Method
		finished := make(chan struct{})
		timer := time.AfterFunc(m.cfg.MaxRequestDuration, func() {
			defer close(finished)
			logger.Error("request timed out",
				zap.Duration("max_duration", m.cfg.MaxRequestDuration),
				zap.String("path", path), zap.String("method", method))
		})
		defer func() {
			if !timer.Stop() {
				<-finished
				if metricCtx, err := cctx.MetricsContextFromGinContext(c); err == nil {
					metricCtx.IsTimeout = true
				}
			}
		}()
		c.Next()
	}
}

type Params struct {
	fx.In
	Cfg *internal.Config
	L   *zap.Logger
}

func New(params Params) *middleware {
	return &middleware{
		l:   params.L,
		cfg: params.Cfg,
	}
}

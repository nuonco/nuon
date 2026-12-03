package apisurface

import (
	"fmt"

	"github.com/gin-gonic/gin"
	"go.uber.org/fx"

	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/require"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
)

type Middleware struct{}

type Params struct {
	fx.In
}

func New(Params) *Middleware {
	return &Middleware{}
}

func (m *Middleware) Handler(required permissions.API) gin.HandlerFunc {
	return func(ctx *gin.Context) {
		// Capabilities authorize operations independently of the listener. Global
		// routes still need an explicit authenticated-identity declaration.
		if cctx.IsPublic(ctx) {
			ctx.Next()
			return
		}
		_, err := cctx.AccountFromGinContext(ctx)
		if err != nil {
			ctx.Error(stderr.ErrAuthorization{
				Err:         err,
				Description: "token is not allowed on this api",
			})
			ctx.Abort()
			return
		}
		if ctx.FullPath() != "" && !require.IsNativeDeclared(ctx) {
			ctx.Error(stderr.ErrSystem{
				Err:         fmt.Errorf("%s route has no native authorization declaration: %s %s", required, ctx.Request.Method, ctx.FullPath()),
				Description: "invalid route authorization configuration",
			})
			ctx.Abort()
			return
		}
		ctx.Next()
	}
}

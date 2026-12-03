package org

import (
	"fmt"

	"github.com/gin-gonic/gin"

	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
)

var _ middlewares.Middleware = (*runnerMiddleware)(nil)

type runnerMiddleware struct {
	selectOrg gin.HandlerFunc
}

func (m *runnerMiddleware) Name() string {
	return "runner_org"
}

func (m *runnerMiddleware) Handler() gin.HandlerFunc {
	return func(ctx *gin.Context) {
		if cctx.IsGlobal(ctx) || cctx.IsPublic(ctx) {
			ctx.Next()
			return
		}

		acct, err := cctx.AccountFromContext(ctx)
		if err != nil {
			ctx.Error(stderr.ErrSystem{
				Err:         fmt.Errorf("no runner account in request"),
				Description: "invalid runner middleware configuration",
			})
			ctx.Abort()
			return
		}

		// Existing workload clients omit the org header. Multi-org callers must
		// select one explicitly, just as they do on the public listener.
		if ctx.GetHeader(orgIDHeaderKey) == "" && ctx.Query("org_id") == "" {
			if len(acct.OrgIDs) != 1 || len(acct.Orgs) != 1 {
				ctx.Error(stderr.ErrAuthorization{Err: fmt.Errorf("an explicit organization is required"), Description: "set X-Nuon-Org-ID"})
				ctx.Abort()
				return
			}
			ctx.Request.Header.Set(orgIDHeaderKey, acct.OrgIDs[0])
		}
		m.selectOrg(ctx)
	}
}

func NewRunner(params Params) *runnerMiddleware {
	return &runnerMiddleware{selectOrg: New(params).Handler()}
}

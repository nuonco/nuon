package require

import (
	"errors"

	"github.com/gin-gonic/gin"

	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
)

// IdentityRoute declares account-self operations that need authentication but no
// selected organization. The listener must also classify the route as global.
func IdentityRoute(router gin.IRouter) *gin.RouterGroup {
	return identityRoute(router, true)
}

// CredentialIdentityRoute declares account-self operations on listeners whose
// credentials select the org themselves, such as the runner API. Like
// IdentityRoute it needs only an authenticated account, not an org capability.
func CredentialIdentityRoute(router gin.IRouter) *gin.RouterGroup {
	return identityRoute(router, false)
}

func identityRoute(router gin.IRouter, global bool) *gin.RouterGroup {
	route := router.Group("", func(ctx *gin.Context) {
		acct, err := cctx.AccountFromContext(ctx.Request.Context())
		if (global && !cctx.IsGlobal(ctx)) || err != nil || acct == nil || acct.ID == "" || cctx.TokenIDFromContext(ctx.Request.Context()) == "" {
			nativeFailure(ctx, stderr.ErrAuthorization{Err: errors.New("authenticated global identity required"), Description: "authenticated global identity required"})
			return
		}
		ctx.Next()
	})
	route.Handlers = append(gin.HandlersChain{declareRoute([]RequirementDescription{{Kind: "identity"}})}, route.Handlers...)
	return route
}

package require

import (
	"fmt"

	"github.com/gin-gonic/gin"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
)

// HumanAccountRoute returns a group that rejects service-account credentials,
// including workload credentials, before the handler runs. Use it for
// account-self routes that only people perform, such as onboarding a new org.
// action completes "service accounts cannot <action>" in the error message.
func HumanAccountRoute(router gin.IRouter, action string) *gin.RouterGroup {
	return router.Group("", func(ctx *gin.Context) {
		acct, err := cctx.AccountFromGinContext(ctx)
		if err == nil && acct.AccountType == app.AccountTypeService {
			err = stderr.ErrAuthorization{
				Err:         fmt.Errorf("service accounts cannot %s", action),
				Description: fmt.Sprintf("Service account tokens cannot %s. Use a user token instead.", action),
				Code:        "human_account_required",
			}
		}
		if err != nil {
			ctx.Error(err)
			ctx.Abort()
			return
		}
		ctx.Next()
	})
}

package service

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
)

// @ID						GetCurrentUser
// @Summary				Get current user
// @Description.markdown	get_current_user.md
// @Tags					general
// @Accept					json
// @Produce				json
// @Security				APIKey
// @Failure				400	{object}	stderr.ErrResponse
// @Failure				401	{object}	stderr.ErrResponse
// @Failure				403	{object}	stderr.ErrResponse
// @Failure				404	{object}	stderr.ErrResponse
// @Failure				500	{object}	stderr.ErrResponse
// @Success				200	{object}	app.Account
// @Router					/v1/general/current-user [GET]
func (s *service) GetCurrentUser(ctx *gin.Context) {
	acct, err := cctx.AccountFromGinContext(ctx)
	if err != nil {
		ctx.Error(err)
		return
	}

	// Roles are loaded to derive org_ids and permissions, but serializing them
	// dominates the response for accounts in many orgs.
	trimmed := *acct
	if err := s.acctClient.LoadMemberships(ctx, &trimmed); err != nil {
		ctx.Error(err)
		return
	}
	trimmed.Roles = nil

	ctx.JSON(http.StatusOK, &trimmed)
}

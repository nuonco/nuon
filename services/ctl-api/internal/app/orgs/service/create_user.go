package service

import (
	"fmt"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
)

type CreateOrgUserRequest struct {
	UserID string `json:"user_id"`
}

// @ID						AddUser
// @Summary				Add a user to the current org
// @Description.markdown	create_org_user.md
// @Param					req	body	CreateOrgUserRequest	true	"Input"
// @Tags					orgs
// @Accept					json
// @Produce				json
// @Security				APIKey
// @Security				OrgID
// @Failure				400	{object}	stderr.ErrResponse
// @Failure				401	{object}	stderr.ErrResponse
// @Failure				403	{object}	stderr.ErrResponse
// @Failure				404	{object}	stderr.ErrResponse
// @Failure				409	{object}	stderr.ErrResponse
// @Failure				500	{object}	stderr.ErrResponse
// @Success				201	{object}	app.Account
// @Router					/v1/orgs/current/user [POST]
func (s *service) CreateUser(ctx *gin.Context) {
	org, err := cctx.OrgFromContext(ctx)
	if err != nil {
		ctx.Error(err)
		return
	}

	acct, err := cctx.AccountFromGinContext(ctx)
	if err != nil {
		ctx.Error(err)
		return
	}

	if err := authz.RequireRequestOrgOperation(ctx.Request.Context(), org.ID, permissions.OrgMemberAdd); err != nil {
		ctx.Error(err)
		return
	}

	var req CreateOrgUserRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		ctx.Error(stderr.ErrUser{
			Err:         fmt.Errorf("unable to parse request: %w", err),
			Description: fmt.Sprintf("unable to parse request: %s", err.Error()),
		})
		return
	}

	role, err := s.authzClient.ResolveAssignableRole(ctx, org.ID, app.RoleTypeOrgAdmin, app.RoleContextTeam)
	if err != nil {
		ctx.Error(err)
		return
	}
	if err := s.authzClient.RequireRequestOrgRoleGrant(cctx.Snapshot(ctx), org.ID, role.ID); err != nil {
		ctx.Error(err)
		return
	}
	if err := s.acctClient.AddCustomerOrgRole(ctx, org.ID, acct.ID, app.RoleTypeOrgAdmin); err != nil {
		ctx.Error(err)
		return
	}
	accounts := []app.Account{*acct}
	if err := s.accountsHelpers.HydrateAccountBindings(ctx, org.ID, accounts); err != nil {
		ctx.Error(err)
		return
	}
	ctx.JSON(http.StatusCreated, accounts[0])
}

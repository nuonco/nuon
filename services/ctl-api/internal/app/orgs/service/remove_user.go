package service

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/accounts/credentialcleanup"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/orgs/helpers"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
)

type RemoveOrgUserRequest struct {
	UserID string `json:"user_id"`
}

// @ID						RemoveUser
// @Summary				Remove a user from the current org
// @Description.markdown	remove_org_user.md
// @Param					req	body	RemoveOrgUserRequest	true	"Input"
// @Tags					orgs
// @Accept					json
// @Produce				json
// @Security				APIKey
// @Security				OrgID
// @Failure				400	{object}	stderr.ErrResponse
// @Failure				401	{object}	stderr.ErrResponse
// @Failure				403	{object}	stderr.ErrResponse
// @Failure				404	{object}	stderr.ErrResponse
// @Failure				500	{object}	stderr.ErrResponse
// @Success				201	{object}	app.Account
// @Router					/v1/orgs/current/remove-user [POST]
func (s *service) RemoveUser(ctx *gin.Context) {
	org, err := cctx.OrgFromContext(ctx)
	if err != nil {
		ctx.Error(err)
		return
	}

	if err := authz.RequireRequestOrgOperation(ctx.Request.Context(), org.ID, permissions.OrgMemberRemove, permissions.ServiceAccountDelete); err != nil {
		ctx.Error(err)
		return
	}
	acct, err := cctx.AccountFromGinContext(ctx)
	if err != nil {
		ctx.Error(err)
		return
	}

	var req RemoveOrgUserRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		ctx.Error(stderr.ErrUser{
			Err:         fmt.Errorf("unable to parse request: %w", err),
			Description: fmt.Sprintf("unable to parse request: %s", err.Error()),
		})
		return
	}

	if req.UserID == "" {
		ctx.Error(stderr.NewInvalidRequest(fmt.Errorf("provide another org member's account ID")))
		return
	}
	if req.UserID == acct.ID {
		ctx.Error(stderr.ErrAuthorization{Err: fmt.Errorf("cannot remove your own access"), Description: "cannot remove your own access"})
		return
	}
	target, err := s.getOrgAccount(ctx, org.ID, req.UserID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			ctx.Error(stderr.ErrNotFound{Err: err, Description: "account not found in org"})
		} else {
			ctx.Error(err)
		}
		return
	}
	operation := permissions.OrgMemberRemove
	if target.AccountType == app.AccountTypeService {
		operation = permissions.ServiceAccountDelete
	}
	if err := authz.RequireRequestOrgOperation(ctx.Request.Context(), org.ID, operation); err != nil {
		ctx.Error(err)
		return
	}
	if err := s.acctClient.RemoveCustomerOrgAccess(ctx, org.ID, req.UserID, false); err != nil {
		ctx.Error(err)
		return
	}
	if err := s.helpers.EnqueueOrgSignal(ctx, helpers.EnqueueOrgSignalParams{
		OrgID: org.ID,
		Signal: credentialcleanup.Request{
			AccountID: req.UserID,
			OrgID:     org.ID,
		}.Signal(),
		IdempotencyKey: credentialcleanup.Request{AccountID: req.UserID, OrgID: org.ID}.IdempotencyKey(),
	}); err != nil {
		ctx.Error(fmt.Errorf("enqueue credential cleanup: %w", err))
		return
	}

	accounts := []app.Account{*acct}
	if err := s.accountsHelpers.HydrateAccountBindings(ctx, org.ID, accounts); err != nil {
		ctx.Error(err)
		return
	}
	ctx.JSON(http.StatusAccepted, accounts[0])
}

package service

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
)

// @ID						GetCurrentAccount
// @Summary				Get current account
// @Description			Get the current account with user journeys and other data
// @Tags					accounts
// @Accept					json
// @Produce				json
// @Security				APIKey
// @Success				200	{object}	app.Account
// @Failure				401	{object}	stderr.ErrResponse
// @Failure				404	{object}	stderr.ErrResponse
// @Failure				500	{object}	stderr.ErrResponse
// @Router					/v1/account [GET]
func (s *service) GetCurrentAccount(ctx *gin.Context) {
	account, err := cctx.AccountFromContext(ctx)
	if err != nil {
		ctx.Error(err)
		return
	}

	// Get full account with all relations
	fullAccount, err := s.getAccount(ctx, account.ID)
	if err != nil {
		ctx.Error(err)
		return
	}

	response, err := s.accountResponse(ctx, fullAccount)
	if err != nil {
		ctx.Error(err)
		return
	}
	ctx.JSON(http.StatusOK, response)
}

// accountResponse adds assignment visibility and org-preset labels to a copy,
// keeping display-only roles out of account persistence and request authority.
func (s *service) accountResponse(ctx *gin.Context, account *app.Account) (*app.Account, error) {
	response := *account
	response.Roles = []app.Role{}
	response.RoleBindings = []app.RoleBinding{}
	for _, orgID := range account.OrgIDs {
		accounts := []app.Account{*account}
		if err := s.helpers.HydrateAccountBindings(ctx, orgID, accounts); err != nil {
			return nil, err
		}
		response.Roles = append(response.Roles, accounts[0].Roles...)
		response.RoleBindings = append(response.RoleBindings, accounts[0].RoleBindings...)
	}
	return &response, nil
}

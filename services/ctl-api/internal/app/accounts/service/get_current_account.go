package service

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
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

	account, err = s.acctClient.FetchAccountIdentity(ctx.Request.Context(), account.ID)
	if err != nil {
		ctx.Error(err)
		return
	}
	response, err := s.accountResponse(ctx, account)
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
	if err := s.acctClient.LoadMemberships(ctx, &response); err != nil {
		return nil, err
	}
	bindings, err := s.helpers.AccountBindings(ctx, response.OrgIDs, []string{response.ID})
	if err != nil {
		return nil, err
	}
	response.Roles = []app.Role{}
	response.RoleBindings = bindings[response.ID]
	seen := map[string]bool{}
	for _, binding := range response.RoleBindings {
		if binding.Role == nil || binding.ScopeKind != permissions.KindOrg ||
			(binding.ScopeID != binding.OrgID && binding.ScopeID != "*") || seen[binding.RoleID] {
			continue
		}
		if role := authz.CompatibilityRole(*binding.Role); role != nil {
			response.Roles = append(response.Roles, *role)
			seen[binding.RoleID] = true
		}
	}
	return &response, nil
}

package service

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
)

type UpdateOrgAccountRoleRequest struct {
	RoleType app.RoleType `json:"role_type" validate:"required"`
}

// @ID						UpdateOrgAccountRole
// @Summary				Change an org member's role
// @Description			Changes the role of an existing member of the current org. Requires org admin. You cannot change your own role, and you cannot demote the last remaining admin.
// @Param					account_id	path	string						true	"account ID"
// @Param					req			body	UpdateOrgAccountRoleRequest	true	"Input"
// @Tags					orgs
// @Accept					json
// @Produce				json
// @Security				APIKey
// @Security				OrgID
// @Failure				400	{object}	stderr.ErrResponse
// @Failure				403	{object}	stderr.ErrResponse
// @Failure				404	{object}	stderr.ErrResponse
// @Success				200	{object}	app.Account
// @Router					/v1/orgs/current/accounts/{account_id}/role [PATCH]
func (s *service) UpdateOrgAccountRole(ctx *gin.Context) {
	accountID := ctx.Param("account_id")

	org, err := cctx.OrgFromContext(ctx)
	if err != nil {
		ctx.Error(err)
		return
	}

	caller, err := cctx.AccountFromGinContext(ctx)
	if err != nil {
		ctx.Error(err)
		return
	}

	if err := authz.RequireRequestOrgOperation(ctx.Request.Context(), org.ID, permissions.OrgMemberRoleUpdate, permissions.ServiceAccountRoleUpdate); err != nil {
		ctx.Error(err)
		return
	}

	var req UpdateOrgAccountRoleRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		ctx.Error(stderr.ErrUser{
			Err:         fmt.Errorf("unable to parse request: %w", err),
			Description: fmt.Sprintf("unable to parse request: %s", err.Error()),
		})
		return
	}

	role, err := s.authzClient.ResolveAssignableRole(ctx, org.ID, req.RoleType, app.RoleContextTeam)
	if err != nil {
		ctx.Error(stderr.ErrUser{
			Err:         fmt.Errorf("invalid role type %s: %w", req.RoleType, err),
			Description: err.Error(),
		})
		return
	}

	if accountID == caller.ID {
		ctx.Error(stderr.ErrAuthorization{
			Err:         fmt.Errorf("cannot change your own role"),
			Description: "you cannot change your own role",
		})
		return
	}

	target, err := s.getOrgAccount(ctx, org.ID, accountID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			ctx.Error(stderr.ErrNotFound{Err: fmt.Errorf("account not found in org")})
			return
		}
		ctx.Error(fmt.Errorf("unable to look up account: %w", err))
		return
	}

	operation := permissions.OrgMemberRoleUpdate
	if target.AccountType == app.AccountTypeService {
		operation = permissions.ServiceAccountRoleUpdate
	}
	if err := authz.RequireRequestOrgOperation(ctx.Request.Context(), org.ID, operation); err != nil {
		ctx.Error(err)
		return
	}
	if err := s.authzClient.RequireRequestOrgRoleGrant(cctx.Snapshot(ctx), org.ID, role.ID); err != nil {
		ctx.Error(err)
		return
	}

	if err := s.acctClient.SetCustomerOrgRole(ctx, org.ID, accountID, req.RoleType); err != nil {
		ctx.Error(fmt.Errorf("unable to change member role: %w", err))
		return
	}

	updated, err := s.getOrgAccount(ctx, org.ID, accountID)
	if err != nil {
		ctx.Error(fmt.Errorf("unable to reload account: %w", err))
		return
	}

	ctx.JSON(http.StatusOK, updated)
}

func (s *service) getOrgAccount(ctx context.Context, orgID, accountID string) (*app.Account, error) {
	var account app.Account
	res := s.db.WithContext(ctx).
		Joins("JOIN role_bindings ON role_bindings.principal_id = accounts.id AND role_bindings.principal_type = ? AND role_bindings.org_id = ? AND role_bindings.deleted_at = 0", app.BindingPrincipalAccount, orgID).
		Where("accounts.id = ?", accountID).
		Group("accounts.id").
		First(&account)
	if res.Error != nil {
		return nil, res.Error
	}
	accounts := []app.Account{account}
	if err := s.accountsHelpers.HydrateAccountBindings(ctx, orgID, accounts); err != nil {
		return nil, err
	}
	return &accounts[0], nil
}

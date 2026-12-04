package service

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/account"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
)

type AccessErrorResponse struct {
	Error     string `json:"error"`
	UserError bool   `json:"user_error"`
	account.AccessError
}

// @ID GetAccountAccess
// @Summary Inspect the complete account access snapshot in the current org
// @Tags accounts
// @Produce json
// @Security APIKey
// @Security OrgID
// @Param account_id path string true "Account ID"
// @Success 200 {object} account.AccountAccess
// @Header 200 {string} ETag "Opaque snapshot validator for this caller, required by SetAccountAccess. It also covers caller-visible labels and the manage capability, so a rename or a change to the caller's own access returns 412."
// @Failure 403 {object} stderr.ErrResponse
// @Failure 404 {object} stderr.ErrResponse
// @Failure 500 {object} stderr.ErrResponse
// @Router /v1/accounts/{account_id}/access [get]
func (s *service) GetAccountAccess(ctx *gin.Context) {
	orgID, err := cctx.OrgIDFromContext(ctx)
	if err != nil {
		ctx.Error(err)
		return
	}
	result, err := s.acctClient.GetAccountAccess(ctx, orgID, ctx.Param("account_id"))
	if err != nil {
		s.accountAccessError(ctx, err)
		return
	}
	ctx.Header("Cache-Control", "no-store")
	ctx.Header("ETag", result.ETag())
	ctx.JSON(http.StatusOK, result)
}

// @ID SetAccountAccess
// @Summary Atomically replace the complete editable account binding set
// @Description Retain an existing binding by binding_id; new entries use role_id and scope. Protected bindings are not submitted. Missing/null bindings are invalid. Conflicts require review, never an automatic retry.
// @Tags accounts
// @Accept json
// @Produce json
// @Security APIKey
// @Security OrgID
// @Param account_id path string true "Account ID"
// @Param If-Match header string true "Exact strong ETag returned by GetAccountAccess; wildcard is not supported"
// @Param req body account.SetAccountAccessRequest true "Desired complete editable binding set and reviewed catalog revision"
// @Success 200 {object} account.AccountAccess
// @Header 200 {string} ETag "Committed snapshot validator"
// @Failure 400 {object} AccessErrorResponse
// @Failure 403 {object} AccessErrorResponse
// @Failure 404 {object} AccessErrorResponse
// @Failure 409 {object} AccessErrorResponse
// @Failure 412 {object} AccessErrorResponse
// @Failure 428 {object} AccessErrorResponse
// @Failure 500 {object} stderr.ErrResponse
// @Router /v1/accounts/{account_id}/access [put]
func (s *service) SetAccountAccess(ctx *gin.Context) {
	orgID, err := cctx.OrgIDFromContext(ctx)
	if err != nil {
		ctx.Error(err)
		return
	}
	var req account.SetAccountAccessRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		ctx.Error(stderr.NewInvalidRequest(err))
		return
	}
	result, err := s.acctClient.SetAccountAccess(ctx, orgID, ctx.Param("account_id"), ctx.GetHeader("If-Match"), req)
	if err != nil {
		s.accountAccessError(ctx, err)
		return
	}
	ctx.Header("Cache-Control", "no-store")
	ctx.Header("ETag", result.ETag())
	ctx.JSON(http.StatusOK, result)
}

func (s *service) accountAccessError(ctx *gin.Context, err error) {
	ctx.Header("Cache-Control", "no-store")
	var accessError account.AccessError
	if errors.As(err, &accessError) {
		ctx.JSON(accessError.Status, AccessErrorResponse{Error: accessError.Code, UserError: true, AccessError: accessError})
		return
	}
	ctx.Error(bindingError(err))
}

// @ID GetServiceAccount
// @Summary Get a service account in the current org
// @Tags accounts
// @Produce json
// @Security APIKey
// @Security OrgID
// @Param account_id path string true "Service account ID"
// @Success 200 {object} ServiceAccount
// @Failure 403 {object} stderr.ErrResponse
// @Failure 404 {object} stderr.ErrResponse
// @Failure 500 {object} stderr.ErrResponse
// @Router /v1/service-accounts/{account_id} [get]
func (s *service) GetServiceAccount(ctx *gin.Context) {
	org, err := s.helpers.RequireOrgOperation(ctx, permissions.ServiceAccountsRead)
	if err != nil {
		ctx.Error(err)
		return
	}
	accountID := ctx.Param("account_id")
	if accountID == "" {
		ctx.Error(stderr.ErrNotFound{Err: gorm.ErrRecordNotFound})
		return
	}
	var principal app.Account
	if err := s.db.WithContext(ctx).Where(app.Account{ID: accountID, AccountType: app.AccountTypeService}).Take(&principal).Error; err != nil {
		ctx.Error(bindingError(err))
		return
	}
	accounts := []app.Account{principal}
	if err := s.helpers.HydrateAccountBindings(ctx, org.ID, accounts); err != nil {
		ctx.Error(err)
		return
	}
	principal = accounts[0]
	if len(principal.RoleBindings) == 0 {
		ctx.Error(stderr.ErrNotFound{Err: gorm.ErrRecordNotFound, Description: "service account not found in org"})
		return
	}
	ids := []string{principal.ID}
	classes, err := s.classifyServiceAccounts(ctx, org.ID, ids)
	if err != nil {
		ctx.Error(err)
		return
	}
	if err := s.enrichServiceAccountOwners(ctx, org, serviceAccountOwners(classes, ids)); err != nil {
		ctx.Error(err)
		return
	}
	class := classes.get(principal.ID)
	ctx.Header("Cache-Control", "no-store")
	ctx.JSON(http.StatusOK, ServiceAccount{Account: principal, SystemAccount: class.System, Purposes: class.Purposes, ManagedServiceAccount: class.Managed})
}

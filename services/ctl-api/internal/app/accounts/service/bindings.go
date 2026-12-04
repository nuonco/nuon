package service

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/account"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
)

// @ID ListRoleDefinitions
// @Summary List the current org's native role definitions
// @Tags accounts
// @Produce json
// @Security APIKey
// @Security OrgID
// @Success 200 {array} authz.RoleDefinitionView
// @Header 200 {string} X-Nuon-Role-Catalog-Revision "Reviewed role assignment catalog revision"
// @Failure 401 {object} stderr.ErrResponse
// @Failure 403 {object} stderr.ErrResponse
// @Failure 500 {object} stderr.ErrResponse
// @Router /v1/role-definitions [GET]
func (s *service) ListRoleDefinitions(ctx *gin.Context) {
	org, err := s.helpers.RequireOrgOperation(ctx, permissions.RolesRead)
	if err != nil {
		ctx.Error(err)
		return
	}
	definitions, revision, err := s.authzClient.AssignmentCatalog(ctx, org.ID)
	if err != nil {
		ctx.Error(err)
		return
	}
	ctx.Header("Cache-Control", "no-store")
	ctx.Header("X-Nuon-Role-Catalog-Revision", revision)
	ctx.JSON(http.StatusOK, definitions)
}

func (s *service) bindingPrincipal(ctx *gin.Context, write bool) (*app.Org, *app.Account, error) {
	memberOperation, serviceOperation := permissions.OrgMembersRead, permissions.ServiceAccountsRead
	if write {
		memberOperation, serviceOperation = permissions.OrgMemberRoleUpdate, permissions.ServiceAccountRoleUpdate
	}
	org, err := cctx.OrgFromContext(ctx)
	if err != nil {
		return nil, nil, err
	}
	if err := authz.RequireRequestOrgOperation(ctx.Request.Context(), org.ID, memberOperation, serviceOperation); err != nil {
		return nil, nil, err
	}
	var principal app.Account
	err = s.db.WithContext(ctx).Where(app.Account{ID: ctx.Param("account_id")}).Take(&principal).Error
	if err != nil {
		return nil, nil, bindingError(err)
	}
	accounts := []app.Account{principal}
	if err := s.helpers.HydrateAccountBindings(ctx, org.ID, accounts); err != nil {
		return nil, nil, err
	}
	principal = accounts[0]
	// Membership is checked before the type-specific capability so callers
	// cannot learn the type of accounts outside the org. Hydrated bindings
	// include stale ones, so accounts that only hold stale bindings stay
	// manageable.
	if len(principal.RoleBindings) == 0 {
		return nil, nil, stderr.ErrNotFound{Err: gorm.ErrRecordNotFound, Description: "account not found in org"}
	}
	operation := memberOperation
	if principal.AccountType == app.AccountTypeService {
		operation = serviceOperation
	}
	if err := authz.RequireRequestOrgOperation(ctx.Request.Context(), org.ID, operation); err != nil {
		return nil, nil, err
	}
	return org, &principal, nil
}

func bindingError(err error) error {
	var denied stderr.ErrAuthorization
	if errors.As(err, &denied) {
		return err
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return stderr.ErrNotFound{Err: err, Description: "binding, role, scope or account not found in org"}
	}
	if errors.Is(err, app.ErrInvalidRoleBinding) {
		return stderr.ErrUser{Err: err, Description: err.Error()}
	}
	return err
}

// @ID ListAccountBindings
// @Summary List an account's bindings in the current org
// @Tags accounts
// @Produce json
// @Security APIKey
// @Security OrgID
// @Param account_id path string true "account ID"
// @Success 200 {array} app.RoleBinding
// @Failure 401 {object} stderr.ErrResponse
// @Failure 403 {object} stderr.ErrResponse
// @Failure 404 {object} stderr.ErrResponse
// @Failure 500 {object} stderr.ErrResponse
// @Router /v1/accounts/{account_id}/bindings [GET]
func (s *service) ListAccountBindings(ctx *gin.Context) {
	_, principal, err := s.bindingPrincipal(ctx, false)
	if err != nil {
		ctx.Error(err)
		return
	}
	ctx.JSON(http.StatusOK, principal.RoleBindings)
}

// @ID GrantAccountBinding
// @Summary Grant a binding to an existing org account
// @Tags accounts
// @Accept json
// @Produce json
// @Security APIKey
// @Security OrgID
// @Param account_id path string true "account ID"
// @Param req body account.BindingAssignment true "Binding assignment"
// @Success 201 {object} app.RoleBinding
// @Failure 400 {object} stderr.ErrResponse
// @Failure 401 {object} stderr.ErrResponse
// @Failure 403 {object} stderr.ErrResponse
// @Failure 404 {object} stderr.ErrResponse
// @Failure 500 {object} stderr.ErrResponse
// @Router /v1/accounts/{account_id}/bindings [POST]
func (s *service) GrantAccountBinding(ctx *gin.Context) {
	s.assignAccountBinding(ctx, false)
}

// @ID ReplaceAccountBinding
// @Summary Replace an account binding in the current org
// @Tags accounts
// @Accept json
// @Produce json
// @Security APIKey
// @Security OrgID
// @Param account_id path string true "account ID"
// @Param binding_id path string true "binding ID"
// @Param req body account.BindingAssignment true "Replacement binding assignment"
// @Success 200 {object} app.RoleBinding
// @Failure 400 {object} stderr.ErrResponse
// @Failure 401 {object} stderr.ErrResponse
// @Failure 403 {object} stderr.ErrResponse
// @Failure 404 {object} stderr.ErrResponse
// @Failure 500 {object} stderr.ErrResponse
// @Router /v1/accounts/{account_id}/bindings/{binding_id} [PATCH]
func (s *service) ReplaceAccountBinding(ctx *gin.Context) {
	s.assignAccountBinding(ctx, true)
}

func (s *service) assignAccountBinding(ctx *gin.Context, replace bool) {
	org, principal, err := s.bindingPrincipal(ctx, true)
	if err != nil {
		ctx.Error(err)
		return
	}
	var req account.BindingAssignment
	if err := ctx.ShouldBindJSON(&req); err != nil {
		ctx.Error(stderr.NewInvalidRequest(err))
		return
	}
	var binding *app.RoleBinding
	status := http.StatusCreated
	if replace {
		status = http.StatusOK
		binding, err = s.acctClient.ReplaceBinding(ctx, org.ID, principal.ID, ctx.Param("binding_id"), req)
	} else {
		binding, err = s.acctClient.GrantBinding(ctx, org.ID, principal.ID, req)
	}
	if err != nil {
		ctx.Error(bindingError(err))
		return
	}
	binding.Role, err = binding.ResolveRole(s.db.WithContext(ctx))
	if err != nil {
		ctx.Error(err)
		return
	}
	ctx.JSON(status, binding)
}

// @ID RevokeAccountBinding
// @Summary Revoke an account binding in the current org
// @Tags accounts
// @Security APIKey
// @Security OrgID
// @Param account_id path string true "account ID"
// @Param binding_id path string true "binding ID"
// @Success 204
// @Failure 400 {object} stderr.ErrResponse
// @Failure 401 {object} stderr.ErrResponse
// @Failure 403 {object} stderr.ErrResponse
// @Failure 404 {object} stderr.ErrResponse
// @Failure 500 {object} stderr.ErrResponse
// @Router /v1/accounts/{account_id}/bindings/{binding_id} [DELETE]
func (s *service) RevokeAccountBinding(ctx *gin.Context) {
	org, principal, err := s.bindingPrincipal(ctx, true)
	if err != nil {
		ctx.Error(err)
		return
	}
	if err := s.acctClient.RevokeBinding(ctx, org.ID, principal.ID, ctx.Param("binding_id")); err != nil {
		ctx.Error(bindingError(err))
		return
	}
	ctx.Status(http.StatusNoContent)
}

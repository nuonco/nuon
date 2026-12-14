package service

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/nuonco/nuon/pkg/analytics/events"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/apps/helpers"
	orginvitecreated "github.com/nuonco/nuon/services/ctl-api/internal/app/orgs/signals/invite_created"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/account"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
)

type CreateOrgInviteRequest struct {
	Email    string                 `json:"email" validate:"required"`
	RoleType app.RoleType           `json:"role_type,omitempty"`
	Bindings []app.OrgInviteBinding `json:"bindings" swaggerignore:"true"`
}

type CreateScopedOrgInviteRequest struct {
	Email    string                 `json:"email" binding:"required"`
	Bindings []app.OrgInviteBinding `json:"bindings" binding:"required,min=1"`
}

// @ID						CreateOrgInvite
// @Summary				Invite a user to the current org
// @Description.markdown	create_org_invite.md
// @Param					req	body	CreateOrgInviteRequest	true	"Input"
// @Tags					orgs
// @Accept					json
// @Produce				json
// @Security				APIKey
// @Security				OrgID
// @Failure				400	{object}	account.AccessErrorResponse
// @Failure				401	{object}	stderr.ErrResponse
// @Failure				403	{object}	account.AccessErrorResponse
// @Failure				404	{object}	account.AccessErrorResponse
// @Failure				409	{object}	stderr.ErrResponse
// @Failure				500	{object}	stderr.ErrResponse
// @Success				201	{object}	app.OrgInvite
// @Router					/v1/orgs/current/invites [POST]
func (s *service) CreateOrgInvite(ctx *gin.Context) {
	s.createOrgInvite(ctx, false)
}

// @ID CreateScopedOrgInvite
// @Summary Invite a user with scoped standard role bindings
// @Param req body CreateScopedOrgInviteRequest true "Email and nonempty bindings"
// @Tags orgs
// @Accept json
// @Produce json
// @Security APIKey
// @Security OrgID
// @Failure 400 {object} account.AccessErrorResponse
// @Failure 401 {object} stderr.ErrResponse
// @Failure 403 {object} account.AccessErrorResponse
// @Failure 404 {object} account.AccessErrorResponse
// @Failure 409 {object} stderr.ErrResponse
// @Failure 500 {object} stderr.ErrResponse
// @Success 201 {object} app.OrgInvite
// @Router /v1/orgs/current/invites/scoped [POST]
func (s *service) CreateScopedOrgInvite(ctx *gin.Context) {
	s.createOrgInvite(ctx, true)
}

func (s *service) createOrgInvite(ctx *gin.Context, scoped bool) {
	org, err := cctx.OrgFromContext(ctx)
	if err != nil {
		ctx.Error(err)
		return
	}

	if err := authz.RequireRequestOrgOperation(ctx.Request.Context(), org.ID, permissions.OrgInviteCreate); err != nil {
		ctx.Error(err)
		return
	}

	var req CreateOrgInviteRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		ctx.Error(stderr.ErrUser{
			Err:         fmt.Errorf("unable to parse request: %w", err),
			Description: fmt.Sprintf("unable to parse request: %s", err.Error()),
		})
		return
	}

	if req.Email == "" {
		ctx.Error(stderr.ErrUser{
			Err:         fmt.Errorf("email is required"),
			Description: "email is required",
		})
		return
	}

	if !helpers.IsEmail(req.Email) {
		ctx.Error(stderr.ErrUser{
			Err:         fmt.Errorf("invalid email"),
			Description: "invalid email",
		})

		return
	}

	if scoped && (len(req.Bindings) == 0 || req.RoleType != "") {
		ctx.JSON(http.StatusBadRequest, account.AccessErrorResponse{Error: "invalid_invite", UserError: true, AccessError: account.AccessError{Code: "invalid_invite", Description: "scoped invites require nonempty bindings and do not accept role_type"}})
		return
	}
	if !scoped && req.Bindings != nil {
		ctx.JSON(http.StatusBadRequest, account.AccessErrorResponse{Error: "invalid_invite", UserError: true, AccessError: account.AccessError{Code: "invalid_invite", Description: "use POST /v1/orgs/current/invites/scoped for bindings"}})
		return
	}
	invite := app.OrgInvite{OrgID: org.ID, Email: req.Email, Status: app.OrgInviteStatusPending, RoleType: req.RoleType, Bindings: req.Bindings}
	if invite.Bindings == nil && invite.RoleType == "" {
		invite.RoleType = app.RoleTypeOrgAdmin
	}

	if err := s.acctClient.CreateOrgInvite(ctx, &invite); err != nil {
		var accessError account.AccessError
		if errors.As(err, &accessError) {
			ctx.JSON(accessError.Status, account.AccessErrorResponse{Error: accessError.Code, UserError: true, AccessError: accessError})
			return
		}
		ctx.Error(fmt.Errorf("unable to create invite: %w", err))
		return
	}

	queueID, err := s.getOrgSignalsQueueID(ctx, org.ID)
	if err != nil {
		ctx.Error(fmt.Errorf("unable to get org signals queue: %w", err))
		return
	}
	if err := s.enqueueOrgSignal(ctx, queueID, &orginvitecreated.Signal{
		OrgID:    org.ID,
		InviteID: invite.ID,
		LoginURL: s.cfg.AppURL,
	}, org.ID); err != nil {
		ctx.Error(fmt.Errorf("enqueue signal: %w", err))
		return
	}
	ctx.JSON(http.StatusCreated, invite)

	s.analyticsClient.Track(ctx, events.InviteSent, map[string]interface{}{
		"invite_id": invite.ID,
		"email":     invite.Email,
		"org_id":    invite.OrgID,
		"role_type": invite.RoleType,
	})
}

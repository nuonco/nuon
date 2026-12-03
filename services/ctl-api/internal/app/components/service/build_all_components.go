package service

import (
	"errors"
	"fmt"
	"io"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/go-playground/validator/v10"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	buildsignal "github.com/nuonco/nuon/services/ctl-api/internal/app/components/signals/build"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
	queueclient "github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/client"
	validatorPkg "github.com/nuonco/nuon/services/ctl-api/internal/pkg/validator"
)

type BuildAllComponentsRequest struct{}

func (c *BuildAllComponentsRequest) Validate(v *validator.Validate) error {
	if err := v.Struct(c); err != nil {
		return validatorPkg.FormatValidationError(err)
	}
	return nil
}

// @ID						BuildAllComponents
// @Summary				create component build
// @Description.markdown	build_all_components.md
// @Param					app_id	path	string						true	"component ID"
// @Param					req				body	BuildAllComponentsRequest	true	"Input"
// @Tags					components
// @Accept					json
// @Produce				json
// @Security				APIKey
// @Security				OrgID
// @Failure				400	{object}	stderr.ErrResponse
// @Failure				401	{object}	stderr.ErrResponse
// @Failure				403	{object}	stderr.ErrResponse
// @Failure				404	{object}	stderr.ErrResponse
// @Failure				500	{object}	stderr.ErrResponse
// @Success				201	{array}		app.ComponentBuild
// @Router					/v1/apps/{app_id}/components/build-all [POST]
func (s *service) BuildAllComponents(ctx *gin.Context) {
	appID := ctx.Param("app_id")

	var req BuildAllComponentsRequest
	if err := ctx.ShouldBindJSON(&req); err != nil && !errors.Is(err, io.EOF) {
		ctx.Error(stderr.NewInvalidRequest(err))
		return
	}
	if err := req.Validate(s.v); err != nil {
		ctx.Error(fmt.Errorf("invalid request: %w", err))
		return

	}

	orgID, err := cctx.OrgIDFromContext(ctx)
	if err != nil {
		ctx.Error(err)
		return
	}
	var comp []*app.Component
	if err := s.db.WithContext(ctx.Request.Context()).Where(app.Component{AppID: appID, OrgID: orgID}).Find(&comp).Error; err != nil {
		ctx.Error(fmt.Errorf("unable to list components: %w", err))
		return
	}
	authority, err := authz.RequestAuthority(ctx.Request.Context())
	if err != nil {
		ctx.Error(err)
		return
	}
	// Validate the entire captured set before creating the first build or signal.
	for _, c := range comp {
		if _, err := authority.Require(authz.Requirement{Operation: permissions.ComponentBuildCreate, Target: componentTarget(c)}); err != nil {
			ctx.Error(stderr.ErrNotFound{Err: err, Description: "component not found"})
			return
		}
	}

	var blds []*app.ComponentBuild

	for _, c := range comp {
		bld, err := s.helpers.CreateComponentBuild(ctx, c.ID, true, nil)
		if err != nil {
			ctx.Error(err)
			return
		}

		q, err := s.queueClient.GetDefaultQueueByOwner(ctx, c.ID, "components")
		if err != nil {
			ctx.Error(fmt.Errorf("unable to get component queue: %w", err))
			return
		}

		if _, err := s.queueClient.EnqueueSignal(ctx, &queueclient.EnqueueSignalRequest{
			QueueID:   q.ID,
			OwnerID:   bld.ID,
			OwnerType: "component_builds",
			Signal: &buildsignal.Signal{
				ComponentID: c.ID,
				BuildID:     bld.ID,
			},
		}); err != nil {
			ctx.Error(fmt.Errorf("unable to enqueue build signal: %w", err))
			return
		}

		blds = append(blds, bld)
	}

	ctx.JSON(http.StatusCreated, blds)
}

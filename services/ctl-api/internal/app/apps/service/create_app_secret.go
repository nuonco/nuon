package service

import (
	"context"
	"fmt"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/go-playground/validator/v10"
	"gorm.io/gorm/clause"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
	validatorPkg "github.com/nuonco/nuon/services/ctl-api/internal/pkg/validator"
)

type CreateAppSecretRequest struct {
	Name  string `json:"name" validate:"required,entity_name"`
	Value string `json:"value" validate:"required"`
}

func (c *CreateAppSecretRequest) Validate(v *validator.Validate) error {
	if err := v.Struct(c); err != nil {
		return validatorPkg.FormatValidationError(err)
	}
	return nil
}

// @ID						CreateAppSecretV2
// @Summary				create an app secret
// @Description.markdown	create_app_secret.md
// @Tags					apps
// @Accept					json
// @Param					req		body	CreateAppSecretRequest	true	"Input"
// @Param					app_id	path	string					true	"app ID"
// @Produce				json
// @Security				APIKey
// @Security				OrgID
// @Failure				400	{object}	stderr.ErrResponse
// @Failure				401	{object}	stderr.ErrResponse
// @Failure				403	{object}	stderr.ErrResponse
// @Failure				404	{object}	stderr.ErrResponse
// @Failure				409	{object}	stderr.ErrResponse
// @Failure				500	{object}	stderr.ErrResponse
// @Success				201	{object}	app.AppSecret
// @Router					/v1/apps/{app_id}/secrets [post]
func (s *service) CreateAppSecretV2(ctx *gin.Context) {
	org, err := cctx.OrgFromContext(ctx)
	if err != nil {
		ctx.Error(err)
		return
	}

	appID := ctx.Param("app_id")

	var req CreateAppSecretRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		ctx.Error(stderr.NewInvalidRequest(err))
		return
	}
	if err := req.Validate(s.v); err != nil {
		ctx.Error(fmt.Errorf("invalid request: %w", err))
		return
	}

	app, err := s.createAppSecret(ctx.Request.Context(), org.ID, appID, &req)
	if err != nil {
		ctx.Error(fmt.Errorf("unable to create app secret: %w", err))
		return
	}

	ctx.JSON(http.StatusCreated, app)
}

//		@ID						CreateAppSecret
//		@Summary				create an app secret
//		@Description.markdown	create_app_secret.md
//		@Tags					apps
//		@Accept					json
//		@Param					req		body	CreateAppSecretRequest	true	"Input"
//		@Param					app_id	path	string					true	"app ID"
//		@Produce				json
//		@Security				APIKey
//		@Security				OrgID
//	 @Deprecated     true
//		@Failure				400	{object}	stderr.ErrResponse
//		@Failure				401	{object}	stderr.ErrResponse
//		@Failure				403	{object}	stderr.ErrResponse
//		@Failure				404	{object}	stderr.ErrResponse
//		@Failure				409	{object}	stderr.ErrResponse
//		@Failure				500	{object}	stderr.ErrResponse
//		@Success				201	{object}	app.AppSecret
//		@Router					/v1/apps/{app_id}/secret [post]
func (s *service) CreateAppSecret(ctx *gin.Context) {
	org, err := cctx.OrgFromContext(ctx)
	if err != nil {
		ctx.Error(err)
		return
	}

	appID := ctx.Param("app_id")

	var req CreateAppSecretRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		ctx.Error(stderr.NewInvalidRequest(err))
		return
	}
	if err := req.Validate(s.v); err != nil {
		ctx.Error(fmt.Errorf("invalid request: %w", err))
		return
	}

	app, err := s.createAppSecret(ctx.Request.Context(), org.ID, appID, &req)
	if err != nil {
		ctx.Error(fmt.Errorf("unable to create app secret: %w", err))
		return
	}

	ctx.JSON(http.StatusCreated, app)
}

func (s *service) createAppSecret(ctx context.Context, orgID, appRef string, req *CreateAppSecretRequest) (*app.AppSecret, error) {
	currentApp, err := s.findAppRef(ctx, orgID, appRef)
	if err != nil {
		return nil, err
	}

	sec := app.AppSecret{
		OrgID: orgID,
		AppID: currentApp.ID,
		Name:  req.Name,
		Value: req.Value,
	}

	res := s.db.WithContext(ctx).
		Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "name"}, {Name: "app_id"}, {Name: "deleted_at"}},
			UpdateAll: true}).
		Create(&sec)
	if res.Error != nil {
		return nil, fmt.Errorf("unable to create app secret: %w", res.Error)
	}

	return &sec, nil
}

package service

import (
	"fmt"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
)

type EnrollAWSMarketplaceSubscriptionRequest struct {
	RegistrationToken string             `json:"registration_token" validate:"required"`
	AgreementID       string             `json:"agreement_id" validate:"required"`
	ProductID         string             `json:"product_id,omitempty"`
	Region            string             `json:"region,omitempty"`
	Inputs            map[string]*string `json:"inputs,omitempty"`
}

// @ID						EnrollAWSMarketplaceSubscription
// @Summary				enroll an AWS Marketplace subscription
// @Description			Verifies an AWS Marketplace registration token and agreement with the app's seller connection, creates the install for the agreement on first call, and shares its launch values with AWS Marketplace. Call it again with the same agreement until status is ready.
// @Param					app_id	path	string									true	"app ID"
// @Param					req		body	EnrollAWSMarketplaceSubscriptionRequest	true	"Input"
// @Tags					installs
// @Accept					json
// @Produce				json
// @Security				APIKey
// @Security				OrgID
// @Failure				400	{object}	stderr.ErrResponse
// @Failure				401	{object}	stderr.ErrResponse
// @Failure				403	{object}	stderr.ErrResponse
// @Failure				404	{object}	stderr.ErrResponse
// @Failure				500	{object}	stderr.ErrResponse
// @Success				200	{object}	AWSMarketplaceEnrollment
// @Router					/v1/apps/{app_id}/aws-marketplace/enroll [post]
func (s *service) EnrollAWSMarketplaceSubscription(ctx *gin.Context) {
	appID := ctx.Param("app_id")

	var req EnrollAWSMarketplaceSubscriptionRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		ctx.Error(stderr.NewInvalidRequest(err))
		return
	}
	if err := s.v.Struct(req); err != nil {
		ctx.Error(stderr.NewInvalidRequest(err))
		return
	}

	org, err := cctx.OrgFromContext(ctx)
	if err != nil {
		ctx.Error(err)
		return
	}
	cfg, err := s.helpers.LatestMarketplaceConfig(ctx, appID)
	if err != nil || cfg.OrgID != org.ID {
		ctx.Error(stderr.ErrUser{
			Err:         fmt.Errorf("app %s is not configured for AWS Marketplace: %w", appID, err),
			Description: "set aws_marketplace saas_product_id and seller_cloud_connection_id in the app config and sync",
		})
		return
	}
	if req.ProductID == "" {
		req.ProductID = cfg.SaaSProductID
	}

	sub, err := s.resolveMarketplaceSubscription(ctx, []*app.AppAWSMarketplaceConfig{cfg}, req.RegistrationToken, req.AgreementID, req.ProductID)
	if err != nil {
		ctx.Error(marketplaceUserError(err))
		return
	}
	out, err := s.enrollMarketplaceSubscription(ctx, sub, req.Region, req.Inputs)
	if err != nil {
		ctx.Error(marketplaceUserError(err))
		return
	}
	ctx.JSON(http.StatusOK, out)
}

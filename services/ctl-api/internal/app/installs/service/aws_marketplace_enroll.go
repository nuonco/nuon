package service

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/awsmarketplace"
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
// @Description			Verifies an AWS Marketplace registration token and agreement with the app's seller connection, creates the install for the agreement on first call, and shares its launch values with AWS Marketplace. To create the install, send one of the returned regions and only the returned inputs. Call it again with the same agreement until status is ready.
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

	sub, err := s.marketplaceAPISubscription(ctx, appID, req.RegistrationToken, req.AgreementID, req.ProductID)
	if sub != nil && errors.Is(err, awsmarketplace.ErrAgreementEnded) {
		ended, err := s.endedMarketplaceEnrollment(ctx, sub)
		if err != nil {
			ctx.Error(marketplaceUserError(err))
			return
		}
		ctx.JSON(http.StatusOK, ended)
		return
	}
	if err != nil {
		ctx.Error(err)
		return
	}
	out, err := s.enrollMarketplaceSubscription(ctx, sub, req.Region, req.Inputs)
	if err != nil {
		ctx.Error(marketplaceUserError(err))
		return
	}
	switch out.Status {
	case AWSMarketplaceEnrollmentStatusRegionRequired:
		out.Inputs = marketplaceInputs(s.marketplaceBuyerInputs(ctx, sub.cfg))
		for _, r := range marketplaceRegions {
			out.Regions = append(out.Regions, AWSMarketplaceRegion{Code: r.Code, Name: r.Name})
		}
	case AWSMarketplaceEnrollmentStatusAddonRequired:
		out.AddOnURL = awsmarketplace.SubscribeURL(sub.cfg.ContainerProductID)
	}
	ctx.JSON(http.StatusOK, out)
}

// endedMarketplaceEnrollment names the stack a buyer should delete. It leaves the
// stack out when this app has no install for the agreement.
func (s *service) endedMarketplaceEnrollment(ctx context.Context, sub *marketplaceSubscription) (*AWSMarketplaceEnrollment, error) {
	out := sub.enrollment(AWSMarketplaceEnrollmentStatusEnded)
	install, err := s.existingMarketplaceInstall(ctx, sub)
	if err != nil {
		return nil, err
	}
	if install == nil || install.AppID != sub.cfg.AppID {
		out.StackName = ""
		return out, nil
	}
	out.InstallID = install.ID
	if install.AWSAccount != nil && isMarketplaceRegion(install.AWSAccount.Region) {
		out.Region = install.AWSAccount.Region
		out.StackURL = awsmarketplace.StackConsoleURL(out.Region, out.StackName)
	}
	return out, nil
}

// marketplaceAPISubscription resolves a buyer for the app the caller is authorized on.
// An agreement that has ended returns the subscription together with ErrAgreementEnded.
func (s *service) marketplaceAPISubscription(ctx *gin.Context, appID, token, agreementID, productID string) (*marketplaceSubscription, error) {
	org, err := cctx.OrgFromContext(ctx)
	if err != nil {
		return nil, err
	}
	cfg, err := s.helpers.LatestMarketplaceConfig(ctx, appID)
	if err != nil || cfg.OrgID != org.ID {
		return nil, stderr.ErrUser{
			Err:         fmt.Errorf("app %s is not configured for AWS Marketplace: %w", appID, err),
			Description: "set aws_marketplace saas_product_id and seller_cloud_connection_id in the app config and sync",
		}
	}
	if productID == "" {
		productID = cfg.SaaSProductID
	}
	sub, err := s.resolveMarketplaceSubscription(ctx, []*app.AppAWSMarketplaceConfig{cfg}, token, agreementID, productID)
	if sub != nil && errors.Is(err, awsmarketplace.ErrAgreementEnded) {
		return sub, err
	}
	if err != nil {
		return nil, marketplaceUserError(err)
	}
	return sub, nil
}

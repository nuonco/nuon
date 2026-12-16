package service

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/awsmarketplace/listings"
)

type AWSMarketplaceInstallTemplate struct {
	Reported  *app.InstallAWSMarketplaceTemplate     `json:"reported,omitempty"`
	Current   *app.AppAWSMarketplaceTemplateRevision `json:"current,omitempty"`
	Latest    *app.AppAWSMarketplaceTemplateRevision `json:"latest,omitempty"`
	UpToDate  bool                                   `json:"up_to_date"`
	UpdateURL string                                 `json:"update_url,omitempty"`
}

// @ID						GetInstallAWSMarketplaceTemplate
// @Summary				get the AWS Marketplace template revision an install runs
// @Description			Returns the Quick Launch template revision the install's CloudFormation stack last reported, the newest listed revision, and a CloudFormation console link that updates the stack to the newest revision when it runs an older one.
// @Param					install_id	path	string	true	"install ID"
// @Tags					installs
// @Produce				json
// @Security				APIKey
// @Security				OrgID
// @Failure				400	{object}	stderr.ErrResponse
// @Failure				401	{object}	stderr.ErrResponse
// @Failure				403	{object}	stderr.ErrResponse
// @Failure				404	{object}	stderr.ErrResponse
// @Failure				500	{object}	stderr.ErrResponse
// @Success				200	{object}	AWSMarketplaceInstallTemplate
// @Router					/v1/installs/{install_id}/aws-marketplace-template [get]
func (s *service) GetInstallAWSMarketplaceTemplate(ctx *gin.Context) {
	install, err := s.getInstall(ctx, ctx.Param("install_id"))
	if err != nil {
		ctx.Error(err)
		return
	}
	if err := s.helpers.RequireAWSMarketplace(ctx, install.OrgID); err != nil {
		ctx.Error(err)
		return
	}
	revs, err := listings.Revisions(ctx.Request.Context(), s.db, install.AppID)
	if err != nil {
		ctx.Error(err)
		return
	}
	resolved := listings.ResolveInstallTemplate(revs, install.AWSMarketplaceTemplate)
	ctx.JSON(http.StatusOK, AWSMarketplaceInstallTemplate{
		Reported:  install.AWSMarketplaceTemplate,
		Current:   resolved.Current,
		Latest:    resolved.Latest,
		UpToDate:  resolved.UpToDate,
		UpdateURL: resolved.UpdateURL,
	})
}

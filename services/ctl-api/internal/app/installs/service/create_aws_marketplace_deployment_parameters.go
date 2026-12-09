package service

import (
	"fmt"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
)

// marketplacePhoneHomeTokenTimeout matches the regular phone-home token: a deployed
// stack can be updated or deleted years after it was launched.
const marketplacePhoneHomeTokenTimeout = time.Hour * 24 * 365 * 10

// AWSMarketplaceDeploymentParameters is the secret AWS Marketplace stores in the buyer
// account and passes to the install stack as NuonInstallSecretArn.
type AWSMarketplaceDeploymentParameters struct {
	InstallID      string `json:"install_id"`
	RunnerID       string `json:"runner_id"`
	PhoneHomeID    string `json:"phone_home_id"`
	Region         string `json:"region"`
	PhoneHomeToken string `json:"phone_home_token"`
}

// @ID						CreateInstallAWSMarketplaceDeploymentParameters
// @Summary				create the AWS Marketplace deployment parameters for an install
// @Description			Returns the values AWS Marketplace stores in the buyer's deployment parameter secret, including a phone home token for the install's latest stack version. Calling it again returns the same token while it is valid.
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
// @Success				201	{object}	AWSMarketplaceDeploymentParameters
// @Router					/v1/installs/{install_id}/aws-marketplace-deployment-parameters [post]
func (s *service) CreateInstallAWSMarketplaceDeploymentParameters(ctx *gin.Context) {
	install, err := s.getInstall(ctx, ctx.Param("install_id"))
	if err != nil {
		ctx.Error(err)
		return
	}
	if install.AWSAccount == nil || install.AWSAccount.Region == "" {
		ctx.Error(stderr.ErrUser{
			Err:         fmt.Errorf("install %s has no AWS region", install.ID),
			Description: "AWS Marketplace installs need the region they were registered for",
		})
		return
	}

	var runners []app.Runner
	if err := s.db.WithContext(ctx).
		Joins("JOIN runner_groups ON runner_groups.id = runners.runner_group_id").
		Where("runner_groups.owner_id = ?", install.ID).
		Order("runners.created_at desc").
		Limit(1).
		Find(&runners).Error; err != nil {
		ctx.Error(fmt.Errorf("unable to get install runner: %w", err))
		return
	}
	if len(runners) == 0 {
		ctx.Error(stderr.ErrUser{
			Err:         fmt.Errorf("install %s has no runner", install.ID),
			Description: "install has no runner yet",
		})
		return
	}

	var versions []app.InstallStackVersion
	if err := s.db.WithContext(ctx).
		Where(app.InstallStackVersion{InstallID: install.ID}).
		Order("created_at desc").
		Limit(1).
		Find(&versions).Error; err != nil {
		ctx.Error(fmt.Errorf("unable to get install stack version: %w", err))
		return
	}
	if len(versions) == 0 || versions[0].PhoneHomeID == "" {
		ctx.Error(stderr.ErrUser{
			Err:         fmt.Errorf("install %s has no stack version", install.ID),
			Description: "install has no stack version yet",
		})
		return
	}
	version := versions[0]

	token, err := s.acctClient.IssuePhoneHomeToken(ctx, version.ID, marketplacePhoneHomeTokenTimeout)
	if err != nil {
		ctx.Error(fmt.Errorf("unable to issue phone home token: %w", err))
		return
	}

	ctx.JSON(http.StatusCreated, AWSMarketplaceDeploymentParameters{
		InstallID:      install.ID,
		RunnerID:       runners[0].ID,
		PhoneHomeID:    version.PhoneHomeID,
		Region:         install.AWSAccount.Region,
		PhoneHomeToken: token.Token,
	})
}

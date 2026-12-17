package service

import (
	"github.com/gin-gonic/gin"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
)

// marketplaceLaunchInputs runs the launch page's input step the way AWSMarketplaceLaunch does.
func (s *service) marketplaceLaunchInputs(ctx *gin.Context, page *marketplacePage, cfg *app.AppAWSMarketplaceConfig, install *app.Install) (bool, error) {
	launch, err := s.askMarketplaceLaunchInputs(ctx, cfg, install, postedLaunchInputs(ctx))
	if err != nil || launch == nil {
		return false, err
	}
	page.showLaunch(launch)
	return true, nil
}

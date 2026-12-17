package service

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/pkg/oci/dockerhub"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/awsmarketplace/listings"
)

type AWSMarketplaceImageTarget struct {
	BuildID     string `json:"build_id"`
	Source      string `json:"source"`
	Destination string `json:"destination"`
}

// @ID GetAppAWSMarketplaceImages
// @Summary Get image builds to publish for the current Marketplace app config
// @Tags app-bundles
// @Produce json
// @Security APIKey
// @Security OrgID
// @Param app_id path string true "app ID"
// @Success 200 {array} AWSMarketplaceImageTarget
// @Failure 400 {object} stderr.ErrResponse
// @Failure 500 {object} stderr.ErrResponse
// @Router /v1/apps/{app_id}/aws-marketplace/images [get]
func (s *service) GetAppAWSMarketplaceImages(ctx *gin.Context) {
	reqCtx := ctx.Request.Context()
	mp, err := listings.CurrentConfig(reqCtx, s.db, ctx.Param("app_id"))
	if err != nil {
		ctx.Error(stderr.ErrUser{Err: err, Description: "the app has no aws_marketplace config"})
		return
	}
	targets, err := s.marketplaceImageTargets(reqCtx, mp)
	if err != nil {
		ctx.Error(err)
		return
	}
	ctx.JSON(http.StatusOK, targets)
}

func (s *service) marketplaceImageTargets(ctx context.Context, mp *app.AppAWSMarketplaceConfig) ([]AWSMarketplaceImageTarget, error) {
	if mp.ContainerProductID == "" || !repositoryPattern.MatchString(mp.RepositoryPrefix) {
		return nil, stderr.NewInvalidRequest(fmt.Errorf("app images require a container_product_id and valid repository_prefix"))
	}
	var connections []app.ComponentConfigConnection
	if err := s.db.WithContext(ctx).Where(app.ComponentConfigConnection{OrgID: mp.OrgID, AppConfigID: mp.AppConfigID}).Preload("Component").Preload("ExternalImageComponentConfig").Order("id").Find(&connections).Error; err != nil {
		return nil, err
	}
	targets := make([]AWSMarketplaceImageTarget, 0)
	for _, conn := range connections {
		if conn.ExternalImageComponentConfig == nil {
			continue
		}
		build, err := s.activeComponentBuild(ctx, mp.OrgID, conn)
		if err != nil {
			return nil, fmt.Errorf("active image build for %s: %w", conn.Component.Name, err)
		}
		if build.SourceImage == "" || !imageDigestPattern.MatchString(build.SourceDigest) {
			return nil, stderr.NewInvalidRequest(fmt.Errorf("rebuild %s: build %s has no resolved image digest", conn.Component.Name, build.ID))
		}
		repo := app.AWSMarketplaceECRDomain + "/" + mp.RepositoryPrefix + "/" + app.SanitizeMarketplaceRepoLeaf(conn.Component.Name)
		if build.MarketplaceRepository != "" && build.MarketplaceRepository != repo {
			return nil, stderr.NewInvalidRequest(fmt.Errorf("build %s already belongs to another Marketplace repository", build.ID))
		}
		targets = append(targets, AWSMarketplaceImageTarget{
			BuildID:     build.ID,
			Source:      dockerhub.NormalizeReference(build.SourceImage) + "@" + build.SourceDigest,
			Destination: repo + ":" + build.ID,
		})
	}
	return targets, nil
}

func (req *CreateAWSMarketplaceContainerVersionRequest) matchesTargets(targets []AWSMarketplaceImageTarget) bool {
	if len(req.AppBuildIDs) != len(targets) {
		return false
	}
	for _, target := range targets {
		if !slices.Contains(req.AppBuildIDs, target.BuildID) || !slices.Contains(req.Images, target.Destination) {
			return false
		}
	}
	return true
}

func (s *service) trackImageRelease(ctx context.Context, cs *app.AppAWSMarketplaceChangeSet, targets []AWSMarketplaceImageTarget) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := listings.InsertChangeSet(ctx, tx, cs); err != nil {
			return err
		}
		for _, target := range targets {
			repo, _, _ := strings.Cut(target.Destination, ":")
			result := tx.Model(&app.ComponentBuild{}).
				Where(app.ComponentBuild{OrgID: cs.OrgID, ID: target.BuildID}).
				Where("marketplace_repository IS NULL OR marketplace_repository = ''").
				Where("COALESCE(marketplace_change_set_id, '') = '' OR (marketplace_scan_failed AND marketplace_change_set_id <> ?)", cs.ChangeSetID).
				Updates(map[string]any{
					"marketplace_pending_repository": repo,
					"marketplace_change_set_id":      cs.ChangeSetID,
					"marketplace_scan_failed":        false,
				})
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != 0 {
				continue
			}
			var build app.ComponentBuild
			if err := tx.Where(app.ComponentBuild{OrgID: cs.OrgID, ID: target.BuildID}).First(&build).Error; err != nil {
				return err
			}
			if build.MarketplaceRepository != repo && (build.MarketplaceChangeSetID != cs.ChangeSetID || build.MarketplacePendingRepository != repo) {
				return fmt.Errorf("build %s conflicts with another Marketplace release (change set %s)", target.BuildID, build.MarketplaceChangeSetID)
			}
		}
		return nil
	})
}

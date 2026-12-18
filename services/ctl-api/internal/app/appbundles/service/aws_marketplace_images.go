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
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/configdiff"
)

const (
	AWSMarketplaceTargetKindImage    = "image"
	AWSMarketplaceTargetKindArtifact = "artifact"
)

type AWSMarketplaceImageTarget struct {
	BuildID     string `json:"build_id"`
	Source      string `json:"source"`
	Destination string `json:"destination"`
	Kind        string `json:"kind" enums:"image,artifact"`
	Digest      string `json:"digest"`

	sandbox bool
}

const marketplaceSandboxRepository = "nuon-sandbox"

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
	var appRepo *app.AppRepository
	for _, conn := range connections {
		if conn.ExternalImageComponentConfig == nil && !marketplaceArtifactType(conn.Component.Type) {
			continue
		}
		build, err := s.activeComponentBuild(ctx, mp.OrgID, conn)
		if err != nil {
			return nil, fmt.Errorf("active image build for %s: %w", conn.Component.Name, err)
		}
		leaf := app.SanitizeMarketplaceRepoLeaf(conn.Component.Name)
		if leaf == marketplaceSandboxRepository {
			return nil, stderr.NewInvalidRequest(fmt.Errorf("component %s uses the repository name reserved for the sandbox", conn.Component.Name))
		}
		repo := app.AWSMarketplaceECRDomain + "/" + mp.RepositoryPrefix + "/" + leaf
		if build.MarketplaceRepository != "" && build.MarketplaceRepository != repo {
			return nil, stderr.NewInvalidRequest(fmt.Errorf("build %s already belongs to another Marketplace repository", build.ID))
		}
		if conn.ExternalImageComponentConfig != nil {
			if build.SourceImage == "" || !imageDigestPattern.MatchString(build.SourceDigest) {
				return nil, stderr.NewInvalidRequest(fmt.Errorf("rebuild %s: build %s has no resolved image digest", conn.Component.Name, build.ID))
			}
			targets = append(targets, AWSMarketplaceImageTarget{
				BuildID:     build.ID,
				Source:      dockerhub.NormalizeReference(build.SourceImage) + "@" + build.SourceDigest,
				Destination: repo + ":" + build.ID,
				Kind:        AWSMarketplaceTargetKindImage,
				Digest:      build.SourceDigest,
			})
			continue
		}
		if appRepo, err = s.marketplaceAppRepository(ctx, mp, appRepo); err != nil {
			return nil, err
		}
		digest, err := s.resolveArtifact(ctx, appRepo, build.ID)
		if err != nil {
			return nil, fmt.Errorf("artifact for %s build %s: %w", conn.Component.Name, build.ID, err)
		}
		targets = append(targets, AWSMarketplaceImageTarget{
			BuildID:     build.ID,
			Source:      appRepo.RepositoryURI + "@" + digest,
			Destination: repo + ":" + build.ID,
			Kind:        AWSMarketplaceTargetKindArtifact,
			Digest:      digest,
		})
	}
	sandbox, err := configdiff.LatestActiveSandboxBuild(ctx, s.db, mp.AppConfigID)
	if err != nil {
		return nil, fmt.Errorf("active sandbox build: %w", err)
	}
	if sandbox == nil {
		return targets, nil
	}
	if appRepo, err = s.marketplaceAppRepository(ctx, mp, appRepo); err != nil {
		return nil, err
	}
	digest, err := s.resolveArtifact(ctx, appRepo, sandbox.ID)
	if err != nil {
		return nil, fmt.Errorf("artifact for sandbox build %s: %w", sandbox.ID, err)
	}
	return append(targets, AWSMarketplaceImageTarget{
		BuildID:     sandbox.ID,
		Source:      appRepo.RepositoryURI + "@" + digest,
		Destination: app.AWSMarketplaceECRDomain + "/" + mp.RepositoryPrefix + "/" + marketplaceSandboxRepository + ":" + sandbox.ID,
		Kind:        AWSMarketplaceTargetKindArtifact,
		Digest:      digest,
		sandbox:     true,
	}), nil
}

func (s *service) marketplaceAppRepository(ctx context.Context, mp *app.AppAWSMarketplaceConfig, loaded *app.AppRepository) (*app.AppRepository, error) {
	if loaded != nil {
		return loaded, nil
	}
	var current app.App
	if err := s.db.WithContext(ctx).Preload("Repository").Where(app.App{ID: mp.AppID, OrgID: mp.OrgID}).First(&current).Error; err != nil {
		return nil, fmt.Errorf("unable to get app repository: %w", err)
	}
	return &current.Repository, nil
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
			var model any = &app.ComponentBuild{}
			if target.sandbox {
				model = &app.AppSandboxBuild{}
			}
			result := tx.Model(model).
				Where("org_id = ? AND id = ?", cs.OrgID, target.BuildID).
				Where("marketplace_repository IS NULL OR marketplace_repository = ''").
				Where("COALESCE(marketplace_change_set_id, '') = '' OR (marketplace_scan_failed AND marketplace_change_set_id <> ?)", cs.ChangeSetID).
				Updates(marketplaceReleaseFields(target, repo, cs.ChangeSetID))
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != 0 {
				continue
			}
			var build struct {
				MarketplaceRepository        string
				MarketplaceChangeSetID       string
				MarketplacePendingRepository string
			}
			if err := tx.Model(model).Where("org_id = ? AND id = ?", cs.OrgID, target.BuildID).Take(&build).Error; err != nil {
				return err
			}
			if build.MarketplaceRepository != repo && (build.MarketplaceChangeSetID != cs.ChangeSetID || build.MarketplacePendingRepository != repo) {
				return fmt.Errorf("build %s conflicts with another Marketplace release (change set %s)", target.BuildID, build.MarketplaceChangeSetID)
			}
		}
		return nil
	})
}

func marketplaceReleaseFields(target AWSMarketplaceImageTarget, repo, changeSetID string) map[string]any {
	fields := map[string]any{
		"marketplace_pending_repository": repo,
		"marketplace_change_set_id":      changeSetID,
		"marketplace_scan_failed":        false,
	}
	if target.Kind == AWSMarketplaceTargetKindArtifact {
		fields["marketplace_digest"] = target.Digest
	}
	return fields
}

func marketplaceArtifactType(t app.ComponentType) bool {
	switch t {
	case app.ComponentTypeTerraformModule, app.ComponentTypeHelmChart, app.ComponentTypeKubernetesManifest, app.ComponentTypePulumi:
		return true
	}
	return false
}

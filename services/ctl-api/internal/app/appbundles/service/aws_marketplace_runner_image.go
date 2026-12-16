package service

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/awsmarketplace/listings"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
)

var (
	imageTagPattern    = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]{0,127}$`)
	imageDigestPattern = regexp.MustCompile(`^sha256:[a-f0-9]{64}$`)
	repositoryPattern  = regexp.MustCompile(`^[a-z0-9]+(?:[._-][a-z0-9]+)*(?:/[a-z0-9]+(?:[._-][a-z0-9]+)*)*$`)
)

type AWSMarketplaceRunnerImageTarget struct {
	ContainerProductID string                            `json:"container_product_id,omitempty"`
	RepositoryPrefix   string                            `json:"repository_prefix,omitempty"`
	Repository         string                            `json:"repository,omitempty"`
	SourceRepository   string                            `json:"source_repository"`
	SourceTag          string                            `json:"source_tag"`
	Latest             *app.AppAWSMarketplaceRunnerImage `json:"latest,omitempty"`
}

// @ID			GetAppAWSMarketplaceRunnerImage
// @Summary		get where the app's AWS Marketplace runner image is copied from and to
// @Description	Returns the runner image the control plane currently ships, the AWS Marketplace repository a seller copies it into by default, and the runner image last recorded for the app's Marketplace installs.
// @Tags			app-bundles
// @Produce		json
// @Security		APIKey
// @Security		OrgID
// @Param			app_id	path	string	true	"app ID"
// @Success		200	{object}	AWSMarketplaceRunnerImageTarget
// @Failure		400	{object}	stderr.ErrResponse
// @Failure		404	{object}	stderr.ErrResponse
// @Failure		500	{object}	stderr.ErrResponse
// @Router			/v1/apps/{app_id}/aws-marketplace/runner-image [get]
func (s *service) GetAppAWSMarketplaceRunnerImage(ctx *gin.Context) {
	org, err := cctx.OrgFromContext(ctx)
	if err != nil {
		ctx.Error(err)
		return
	}
	reqCtx := ctx.Request.Context()
	appID := ctx.Param("app_id")
	mp, err := listings.CurrentConfig(reqCtx, s.db, appID)
	if err != nil {
		ctx.Error(stderr.ErrUser{Err: err, Description: "the app has no aws_marketplace config"})
		return
	}
	latest, err := s.runnersHelpers.LatestMarketplaceRunnerImage(reqCtx, org.ID, appID)
	if err != nil {
		ctx.Error(err)
		return
	}
	ctx.JSON(http.StatusOK, AWSMarketplaceRunnerImageTarget{
		ContainerProductID: mp.ContainerProductID,
		RepositoryPrefix:   mp.RepositoryPrefix,
		Repository:         app.MarketplaceRunnerRepository(mp.RepositoryPrefix),
		SourceRepository:   s.cfg.RunnerContainerImageURL,
		SourceTag:          s.cfg.RunnerContainerImageTag,
		Latest:             latest,
	})
}

type CreateAWSMarketplaceRunnerImageRequest struct {
	Repository   string `json:"repository"`
	Tag          string `json:"tag"`
	Digest       string `json:"digest"`
	SourceImage  string `json:"source_image"`
	SourceDigest string `json:"source_digest"`
}

type AWSMarketplaceRunnerImageRecorded struct {
	RunnerImage         app.AppAWSMarketplaceRunnerImage `json:"runner_image"`
	UpdatedRunnerGroups int64                            `json:"updated_runner_groups"`
}

// @ID			CreateAppAWSMarketplaceRunnerImage
// @Summary		record the runner image a seller copied into AWS Marketplace
// @Description	Records a runner image the seller copied into their AWS Marketplace container product, and points the runners of the app's Marketplace installs at it. Call this only after the container version that includes the image is published, because AWS Marketplace images cannot be pulled until the version's change set succeeds. Runners switch the next time their container restarts. Installs that are not from AWS Marketplace keep the control plane's runner image.
// @Tags			app-bundles
// @Accept			json
// @Produce		json
// @Security		APIKey
// @Security		OrgID
// @Param			app_id	path	string									true	"app ID"
// @Param			req		body	CreateAWSMarketplaceRunnerImageRequest	true	"Input"
// @Success		201	{object}	AWSMarketplaceRunnerImageRecorded
// @Failure		400	{object}	stderr.ErrResponse
// @Failure		404	{object}	stderr.ErrResponse
// @Failure		500	{object}	stderr.ErrResponse
// @Router			/v1/apps/{app_id}/aws-marketplace/runner-images [post]
func (s *service) CreateAppAWSMarketplaceRunnerImage(ctx *gin.Context) {
	var req CreateAWSMarketplaceRunnerImageRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		ctx.Error(stderr.NewInvalidRequest(err))
		return
	}
	org, err := cctx.OrgFromContext(ctx)
	if err != nil {
		ctx.Error(err)
		return
	}
	reqCtx := ctx.Request.Context()
	appID := ctx.Param("app_id")
	mp, err := listings.CurrentConfig(reqCtx, s.db, appID)
	if err != nil {
		ctx.Error(stderr.ErrUser{Err: err, Description: "the app has no aws_marketplace config"})
		return
	}
	if err := validateMarketplaceRunnerImage(&req, mp.RepositoryPrefix); err != nil {
		ctx.Error(stderr.ErrUser{Err: err, Description: err.Error()})
		return
	}

	img, err := s.recordMarketplaceRunnerImage(reqCtx, org.ID, appID, &req)
	if err != nil {
		ctx.Error(err)
		return
	}
	updated, err := s.runnersHelpers.PointMarketplaceRunners(reqCtx, img)
	if err != nil {
		ctx.Error(err)
		return
	}
	ctx.JSON(http.StatusCreated, AWSMarketplaceRunnerImageRecorded{RunnerImage: *img, UpdatedRunnerGroups: updated})
}

func (s *service) recordMarketplaceRunnerImage(ctx context.Context, orgID, appID string, req *CreateAWSMarketplaceRunnerImageRequest) (*app.AppAWSMarketplaceRunnerImage, error) {
	latest, err := s.runnersHelpers.LatestMarketplaceRunnerImage(ctx, orgID, appID)
	if err != nil {
		return nil, err
	}
	if latest != nil && latest.Repository == req.Repository && latest.Tag == req.Tag && latest.Digest == req.Digest {
		return latest, nil
	}
	img := &app.AppAWSMarketplaceRunnerImage{
		OrgID:        orgID,
		AppID:        appID,
		Repository:   req.Repository,
		Tag:          req.Tag,
		Digest:       req.Digest,
		SourceImage:  req.SourceImage,
		SourceDigest: req.SourceDigest,
	}
	if err := s.db.WithContext(ctx).Create(img).Error; err != nil {
		return nil, fmt.Errorf("unable to record aws marketplace runner image: %w", err)
	}
	return img, nil
}

func validateMarketplaceRunnerImage(req *CreateAWSMarketplaceRunnerImageRequest, repositoryPrefix string) error {
	path, ok := strings.CutPrefix(req.Repository, app.AWSMarketplaceECRDomain+"/")
	if !ok {
		return fmt.Errorf("repository must be in the AWS Marketplace registry %s", app.AWSMarketplaceECRDomain)
	}
	if !repositoryPattern.MatchString(path) {
		return fmt.Errorf("repository %q must be a repository without a tag or digest", req.Repository)
	}
	prefix := strings.Trim(strings.TrimSpace(repositoryPrefix), "/")
	if prefix == "" {
		return errors.New("the app's aws_marketplace config has no repository_prefix; set it to the seller prefix of the container product's repositories before recording a runner image")
	}
	if !strings.HasPrefix(path, prefix+"/") {
		return fmt.Errorf("repository must be under the app's aws_marketplace repository_prefix %s", prefix)
	}
	if !imageTagPattern.MatchString(req.Tag) {
		return fmt.Errorf("tag %q is not a valid image tag", req.Tag)
	}
	if !imageDigestPattern.MatchString(req.Digest) {
		return errors.New("digest must be a sha256 digest")
	}
	if req.SourceDigest != "" && !imageDigestPattern.MatchString(req.SourceDigest) {
		return errors.New("source_digest must be a sha256 digest")
	}
	return nil
}

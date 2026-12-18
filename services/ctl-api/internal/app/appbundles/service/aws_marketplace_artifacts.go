package service

import (
	"context"
	"fmt"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/go-containerregistry/pkg/authn"
	"github.com/google/go-containerregistry/pkg/name"
	"github.com/google/go-containerregistry/pkg/v1/remote"

	"github.com/nuonco/nuon/pkg/aws/credentials"
	"github.com/nuonco/nuon/pkg/oci/marketplacecopy"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/awsmarketplace/listings"
)

type AWSMarketplaceArtifactCopy struct {
	BuildID     string `json:"build_id"`
	Source      string `json:"source"`
	Destination string `json:"destination"`
	Digest      string `json:"digest"`
	Action      string `json:"action" enums:"copied,tagged,unchanged"`
}

// @ID CopyAppAWSMarketplaceArtifact
// @Summary Copy a build artifact into the app's AWS Marketplace container product
// @Description Copies a Terraform, Helm, Kubernetes manifest or Pulumi build of the current Marketplace app config from Nuon's registry into the add-on's repository for that component, by digest and tagged with the build ID, using the seller cloud connection. `nuon marketplace release --app-images` calls this for every artifact target before it creates the version.
// @Tags app-bundles
// @Produce json
// @Security APIKey
// @Security OrgID
// @Param app_id path string true "app ID"
// @Param build_id path string true "component build ID"
// @Success 200 {object} AWSMarketplaceArtifactCopy
// @Failure 400 {object} stderr.ErrResponse
// @Failure 404 {object} stderr.ErrResponse
// @Failure 500 {object} stderr.ErrResponse
// @Router /v1/apps/{app_id}/aws-marketplace/artifacts/{build_id} [post]
func (s *service) CopyAppAWSMarketplaceArtifact(ctx *gin.Context) {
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
	var target *AWSMarketplaceImageTarget
	for i := range targets {
		if targets[i].BuildID == ctx.Param("build_id") && targets[i].Kind == AWSMarketplaceTargetKindArtifact {
			target = &targets[i]
		}
	}
	if target == nil {
		ctx.Error(stderr.ErrNotFound{Err: fmt.Errorf("build %s is not an artifact of the current Marketplace config", ctx.Param("build_id")), Description: "build is not an artifact of the current Marketplace config"})
		return
	}
	src, err := name.NewDigest(target.Source, name.StrictValidation)
	if err != nil {
		ctx.Error(fmt.Errorf("invalid artifact source %q: %w", target.Source, err))
		return
	}
	dst, err := name.NewTag(target.Destination, name.StrictValidation)
	if err != nil {
		ctx.Error(fmt.Errorf("invalid artifact destination %q: %w", target.Destination, err))
		return
	}
	var current app.App
	if err := s.db.WithContext(reqCtx).Preload("Repository").Where(app.App{ID: mp.AppID, OrgID: mp.OrgID}).First(&current).Error; err != nil {
		ctx.Error(fmt.Errorf("unable to get app repository: %w", err))
		return
	}
	srcAuth, err := s.orgRegistryAuth(reqCtx, &current.Repository)
	if err != nil {
		ctx.Error(err)
		return
	}
	sellerCfg, err := s.installsHelpers.MarketplaceSellerAWSConfig(reqCtx, mp.OrgID, mp.SellerCloudConnectionID)
	if err != nil {
		ctx.Error(stderr.ErrUser{Err: err, Description: "unable to use the seller cloud connection"})
		return
	}
	sellerCfg.Region = marketplacecopy.RegistryRegion
	dstAuth, err := marketplacecopy.ECRAuthenticator(reqCtx, sellerCfg)
	if err != nil {
		ctx.Error(err)
		return
	}
	res, err := marketplacecopy.CopyArtifact(reqCtx, marketplacecopy.Request{
		Source:          src,
		Destination:     dst,
		SourceKeychain:  registryKeychain{host: src.RegistryStr(), auth: srcAuth},
		DestinationAuth: dstAuth,
	})
	if err != nil {
		ctx.Error(fmt.Errorf("unable to copy %s to %s: %w", src, dst, err))
		return
	}
	ctx.JSON(http.StatusOK, AWSMarketplaceArtifactCopy{
		BuildID: target.BuildID, Source: target.Source, Destination: target.Destination, Digest: res.Digest, Action: string(res.Action),
	})
}

func (s *service) orgRegistryAuth(ctx context.Context, repo *app.AppRepository) (authn.Authenticator, error) {
	if s.cfg.CloudProvider == string(app.CloudPlatformGCP) {
		return nil, stderr.ErrUser{Err: fmt.Errorf("artifact release needs an AWS control plane"), Description: "publishing build artifacts to AWS Marketplace needs a control plane on AWS"}
	}
	cfg, err := credentials.Fetch(ctx, &credentials.Config{
		Region:     repo.Region,
		AssumeRole: &credentials.AssumeRoleConfig{RoleARN: s.cfg.ManagementIAMRoleARN, SessionName: "aws_marketplace_artifacts"},
	})
	if err != nil {
		return nil, fmt.Errorf("unable to get org registry credentials: %w", err)
	}
	return marketplacecopy.ECRAuthenticator(ctx, cfg)
}

func (s *service) resolveOrgArtifact(ctx context.Context, repo *app.AppRepository, buildID string) (string, error) {
	auth, err := s.orgRegistryAuth(ctx, repo)
	if err != nil {
		return "", err
	}
	ref, err := name.NewTag(repo.RepositoryURI+":"+buildID, name.StrictValidation)
	if err != nil {
		return "", err
	}
	desc, err := remote.Head(ref, remote.WithContext(ctx), remote.WithAuth(auth))
	if err != nil {
		return "", fmt.Errorf("unable to read %s: %w", ref, err)
	}
	return desc.Digest.String(), nil
}

type registryKeychain struct {
	host string
	auth authn.Authenticator
}

func (k registryKeychain) Resolve(r authn.Resource) (authn.Authenticator, error) {
	if r.RegistryStr() == k.host {
		return k.auth, nil
	}
	return authn.Anonymous, nil
}

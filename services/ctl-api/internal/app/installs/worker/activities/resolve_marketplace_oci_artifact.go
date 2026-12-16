package activities

import (
	"context"
	"fmt"
	"strings"

	"go.temporal.io/sdk/workflow"

	"github.com/nuonco/nuon/pkg/generics"
	"github.com/nuonco/nuon/pkg/render"
	"github.com/nuonco/nuon/pkg/types/state"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/orgregistry"
)

type ResolveMarketplaceOCIArtifactRequest struct {
	InstallID       string `validate:"required"`
	InstallDeployID string `validate:"required"`
}

type ResolveMarketplaceOCIArtifactResponse struct {
	Resolved bool                     `json:"resolved"`
	Outputs  state.OCIArtifactOutputs `json:"outputs,omitempty"`
}

const resolveMarketplaceOCIArtifactChange = "resolve-marketplace-oci-artifact-v1"

// MaybeResolveMarketplaceOCIArtifact skips the activity when replaying a workflow
// history recorded before the activity existed.
func MaybeResolveMarketplaceOCIArtifact(ctx workflow.Context, req *ResolveMarketplaceOCIArtifactRequest) (*ResolveMarketplaceOCIArtifactResponse, error) {
	if workflow.GetVersion(ctx, resolveMarketplaceOCIArtifactChange, workflow.DefaultVersion, 1) == workflow.DefaultVersion {
		return &ResolveMarketplaceOCIArtifactResponse{}, nil
	}
	return AwaitResolveMarketplaceOCIArtifact(ctx, req)
}

// @temporal-gen-v2 activity
// @max-retries 3
func (a *Activities) ResolveMarketplaceOCIArtifact(ctx context.Context, req *ResolveMarketplaceOCIArtifactRequest) (*ResolveMarketplaceOCIArtifactResponse, error) {
	if req == nil || req.InstallID == "" || req.InstallDeployID == "" {
		return &ResolveMarketplaceOCIArtifactResponse{}, nil
	}

	var install app.Install
	if err := a.db.WithContext(ctx).
		Table("installs").
		Select("id", "org_id", "app_id", "app_config_id", "labels").
		Where("id = ? AND deleted_at = 0", req.InstallID).
		Scan(&install).Error; err != nil {
		return nil, fmt.Errorf("unable to get install: %w", err)
	}
	if install.ID == "" {
		return nil, fmt.Errorf("install %s not found", req.InstallID)
	}
	if !app.IsAWSMarketplaceInstall(&install) {
		return &ResolveMarketplaceOCIArtifactResponse{}, nil
	}
	enabled, err := a.features.OrgHasFeature(ctx, install.OrgID, app.OrgFeatureAWSMarketplace)
	if err != nil {
		return nil, fmt.Errorf("unable to check aws-marketplace feature: %w", err)
	}
	if !enabled {
		return &ResolveMarketplaceOCIArtifactResponse{}, nil
	}

	var deploy app.InstallDeploy
	if err := a.db.WithContext(ctx).
		Where(app.InstallDeploy{ID: req.InstallDeployID}).
		First(&deploy).Error; err != nil {
		return nil, fmt.Errorf("unable to get install deploy: %w", err)
	}

	var build app.ComponentBuild
	if err := a.db.WithContext(ctx).
		Preload("ComponentConfigConnection.Component").
		Preload("ComponentConfigConnection.ExternalImageComponentConfig").
		Where(app.ComponentBuild{ID: deploy.ComponentBuildID}).
		First(&build).Error; err != nil {
		return nil, fmt.Errorf("unable to get component build: %w", err)
	}

	appCfgID := generics.FirstNonEmptyString(deploy.AppConfigID, install.AppConfigID)
	var mpCfg *app.AppAWSMarketplaceConfig
	if appCfgID != "" {
		var cfgs []app.AppAWSMarketplaceConfig
		if err := a.db.WithContext(ctx).
			Where(app.AppAWSMarketplaceConfig{AppConfigID: appCfgID}).
			Limit(1).
			Find(&cfgs).Error; err != nil {
			return nil, fmt.Errorf("unable to get aws marketplace config: %w", err)
		}
		if len(cfgs) > 0 {
			mpCfg = &cfgs[0]
		}
	}

	componentName := generics.FirstNonEmptyString(
		deploy.ComponentName,
		build.ComponentName,
		build.ComponentConfigConnection.Component.Name,
	)

	if build.ComponentConfigConnection.Type.IsImage() {
		outputs, ok := app.ResolveMarketplaceOCIOutputs(mpCfg, &install, &build, componentName)
		if !ok {
			return &ResolveMarketplaceOCIArtifactResponse{}, nil
		}
		return &ResolveMarketplaceOCIArtifactResponse{
			Resolved: true,
			Outputs:  outputs,
		}, nil
	}

	if build.MarketplaceRepository != "" && strings.HasPrefix(build.MarketplaceDigest, "sha256:") {
		outputs, ok := app.ResolveMarketplaceOCIOutputs(mpCfg, &install, &build, componentName)
		if ok {
			return &ResolveMarketplaceOCIArtifactResponse{
				Resolved: true,
				Outputs:  outputs,
			}, nil
		}
	}

	installState, err := a.GetInstallState(ctx, &GetInstallStateRequest{InstallID: install.ID})
	if err != nil {
		return nil, fmt.Errorf("unable to get install state: %w", err)
	}
	if installState == nil {
		return &ResolveMarketplaceOCIArtifactResponse{}, nil
	}
	stateData, err := installState.AsMap()
	if err != nil {
		return nil, fmt.Errorf("unable to read install state: %w", err)
	}
	ecrRepo, err := render.RenderV2("{{.nuon.sandbox.outputs.ecr.repository_url}}", stateData)
	if err == nil && strings.TrimSpace(ecrRepo) != "" {
		return &ResolveMarketplaceOCIArtifactResponse{}, nil
	}

	client := orgregistry.New(a.v, a.db, a.cfg)
	orgRepo, err := client.Repository(ctx, install.AppID)
	if err != nil {
		return nil, fmt.Errorf("unable to get org registry repository: %w", err)
	}
	if strings.TrimSpace(orgRepo.Repository) == "" {
		return &ResolveMarketplaceOCIArtifactResponse{}, nil
	}

	repository := orgRepo.LoginServer + "/" + orgRepo.Repository
	tag := generics.FirstNonEmptyString(build.SourceDigest, build.ID)
	ref := repository + ":" + build.ID
	if strings.HasPrefix(build.SourceDigest, "sha256:") {
		ref = repository + "@" + build.SourceDigest
	}
	return &ResolveMarketplaceOCIArtifactResponse{
		Resolved: true,
		Outputs: state.OCIArtifactOutputs{
			Repository: repository,
			Tag:        tag,
			Ref:        ref,
			DisplayTag: build.ID,
			Digest:     build.SourceDigest,
			MediaType:  build.SourceMediaType,
			URLs:       []string{ref},
		},
	}, nil
}

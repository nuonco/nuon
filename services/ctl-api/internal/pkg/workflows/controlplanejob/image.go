package controlplanejob

import (
	"context"
	"fmt"

	plantypes "github.com/nuonco/nuon/pkg/plans/types"
	"github.com/nuonco/nuon/pkg/plugins/configs"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	cloudconnectionshelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/cloud-connections/helpers"
)

func imageSource(plan *plantypes.CompositePlan) *configs.OCIRegistryRepository {
	if plan.BuildPlan != nil && plan.BuildPlan.ContainerImagePullPlan != nil {
		return plan.BuildPlan.ContainerImagePullPlan.RepoCfg
	}
	if plan.FetchImageMetadataPlan != nil {
		return plan.FetchImageMetadataPlan.Registry
	}
	return nil
}

func (a *Activities) authorizeImageSource(ctx context.Context, jobID string, plan *plantypes.CompositePlan) error {
	source := imageSource(plan)
	switch {
	case source == nil:
		return nil
	case source.RegistryType != configs.OCIRegistryTypeECR && source.RegistryType != configs.OCIRegistryTypeGAR && source.RegistryType != configs.OCIRegistryTypeACR:
		return nil
	}
	job, err := a.getJob(ctx, jobID)
	if err != nil {
		return err
	}
	if job.OrgID == "" || job.OwnerID == "" || job.OwnerType != "component_builds" {
		return fmt.Errorf("%s source requires an org-owned component build", source.RegistryType)
	}
	var build app.ComponentBuild
	if err := a.db.WithContext(ctx).
		Where(app.ComponentBuild{ID: job.OwnerID, OrgID: job.OrgID}).
		Preload("ComponentConfigConnection.ExternalImageComponentConfig.AWSECRImageConfig").
		Preload("ComponentConfigConnection.ExternalImageComponentConfig.GCPGARImageConfig").
		Preload("ComponentConfigConnection.ExternalImageComponentConfig.AzureACRImageConfig").
		First(&build).Error; err != nil {
		return fmt.Errorf("unable to get %s source build: %w", source.RegistryType, err)
	}
	cfg := build.ComponentConfigConnection.ExternalImageComponentConfig
	if cfg == nil || source.Repository != cfg.ImageURL {
		return fmt.Errorf("component build has no matching %s source configuration", source.RegistryType)
	}
	switch source.RegistryType {
	case configs.OCIRegistryTypeECR:
		if cfg.AWSECRImageConfig == nil {
			return fmt.Errorf("component build has no matching %s source configuration", source.RegistryType)
		}
	case configs.OCIRegistryTypeGAR:
		if cfg.GCPGARImageConfig == nil {
			return fmt.Errorf("component build has no matching %s source configuration", source.RegistryType)
		}
	case configs.OCIRegistryTypeACR:
		if cfg.AzureACRImageConfig == nil {
			return fmt.Errorf("component build has no matching %s source configuration", source.RegistryType)
		}
	default:
		return nil
	}
	_, err = cloudconnectionshelpers.AuthorizeExternalImageSource(ctx, a.cloudConnectionsHelpers, source, build.OrgID, cfg)
	return err
}

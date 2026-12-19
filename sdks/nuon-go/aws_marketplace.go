package nuon

import (
	"context"
	"io"

	"github.com/nuonco/nuon/sdks/nuon-go/client/operations"
	"github.com/nuonco/nuon/sdks/nuon-go/models"
)

func (c *client) GetAppConfigAWSMarketplacePackage(ctx context.Context, appID, configID, bucket, region, keyPrefix, agreementCheckURL string, w io.Writer) error {
	params := &operations.GetAppConfigAWSMarketplacePackageParams{
		Context: ctx, AppID: appID, ConfigID: configID, S3BucketName: bucket, S3BucketRegion: region,
	}
	if keyPrefix != "" {
		params.S3KeyPrefix = &keyPrefix
	}
	if agreementCheckURL != "" {
		params.AgreementCheckURL = &agreementCheckURL
	}
	_, err := c.genClient.Operations.GetAppConfigAWSMarketplacePackage(params, c.getOrgIDAuthInfo(), w)
	return err
}

func (c *client) StageAppConfigAWSMarketplacePackage(ctx context.Context, appID, configID string, req *models.ServiceStageAWSMarketplacePackageRequest) (*models.ServiceAWSMarketplaceStagedPackage, error) {
	resp, err := c.genClient.Operations.StageAppConfigAWSMarketplacePackage(&operations.StageAppConfigAWSMarketplacePackageParams{
		Context: ctx, AppID: appID, ConfigID: configID, Req: req,
	}, c.getOrgIDAuthInfo())
	if err != nil {
		return nil, err
	}
	return resp.Payload, nil
}

func (c *client) CreateAppAWSMarketplaceContainerVersion(ctx context.Context, appID string, req *models.ServiceCreateAWSMarketplaceContainerVersionRequest) (*models.AwsmarketplaceChangeSet, error) {
	resp, err := c.genClient.Operations.CreateAppAWSMarketplaceContainerVersion(&operations.CreateAppAWSMarketplaceContainerVersionParams{
		Context: ctx, AppID: appID, Req: req,
	}, c.getOrgIDAuthInfo())
	if err != nil {
		return nil, err
	}
	return resp.Payload, nil
}

func (c *client) GetAppAWSMarketplaceImages(ctx context.Context, appID string) ([]*models.ServiceAWSMarketplaceImageTarget, error) {
	resp, err := c.genClient.Operations.GetAppAWSMarketplaceImages(&operations.GetAppAWSMarketplaceImagesParams{
		Context: ctx, AppID: appID,
	}, c.getOrgIDAuthInfo())
	if err != nil {
		return nil, err
	}
	return resp.Payload, nil
}

func (c *client) CopyAppAWSMarketplaceArtifact(ctx context.Context, appID, buildID string, dryRun bool) (*models.ServiceAWSMarketplaceArtifactCopy, error) {
	resp, err := c.genClient.Operations.CopyAppAWSMarketplaceArtifact(&operations.CopyAppAWSMarketplaceArtifactParams{
		Context: ctx, AppID: appID, BuildID: buildID, DryRun: &dryRun,
	}, c.getOrgIDAuthInfo())
	if err != nil {
		return nil, err
	}
	return resp.Payload, nil
}

func (c *client) GetAppAWSMarketplaceRunnerImage(ctx context.Context, appID string) (*models.ServiceAWSMarketplaceRunnerImageTarget, error) {
	resp, err := c.genClient.Operations.GetAppAWSMarketplaceRunnerImage(&operations.GetAppAWSMarketplaceRunnerImageParams{
		Context: ctx, AppID: appID,
	}, c.getOrgIDAuthInfo())
	if err != nil {
		return nil, err
	}
	return resp.Payload, nil
}

func (c *client) CreateAppAWSMarketplaceRunnerImage(ctx context.Context, appID string, req *models.ServiceCreateAWSMarketplaceRunnerImageRequest) (*models.ServiceAWSMarketplaceRunnerImageRecorded, error) {
	resp, err := c.genClient.Operations.CreateAppAWSMarketplaceRunnerImage(&operations.CreateAppAWSMarketplaceRunnerImageParams{
		Context: ctx, AppID: appID, Req: req,
	}, c.getOrgIDAuthInfo())
	if err != nil {
		return nil, err
	}
	return resp.Payload, nil
}

func (c *client) GetAppAWSMarketplaceChangeSet(ctx context.Context, appID, changeSetID string) (*models.AwsmarketplaceChangeSet, error) {
	resp, err := c.genClient.Operations.GetAppAWSMarketplaceChangeSet(&operations.GetAppAWSMarketplaceChangeSetParams{
		Context: ctx, AppID: appID, ChangeSetID: changeSetID,
	}, c.getOrgIDAuthInfo())
	if err != nil {
		return nil, err
	}
	return resp.Payload, nil
}

func (c *client) GetAppAWSMarketplaceChangeSets(ctx context.Context, appID string, query *models.GetPaginatedQuery) ([]*models.AppAppAWSMarketplaceChangeSet, bool, error) {
	params := &operations.GetAppAWSMarketplaceChangeSetsParams{Context: ctx, AppID: appID}
	if query != nil {
		if query.Limit > 0 {
			limit := int64(query.Limit)
			params.Limit = &limit
		}
		if query.Offset > 0 {
			offset := int64(query.Offset)
			params.Offset = &offset
		}
	}
	resp, err := c.genClient.Operations.GetAppAWSMarketplaceChangeSets(params, c.getOrgIDAuthInfo())
	if err != nil {
		return nil, false, err
	}
	hasMore := len(resp.Payload) > 0 && query != nil && query.Limit > 0 && len(resp.Payload) >= query.Limit
	return resp.Payload, hasMore, nil
}

func (c *client) GetAppAWSMarketplaceListing(ctx context.Context, appID string) (*models.ServiceAWSMarketplaceListing, error) {
	resp, err := c.genClient.Operations.GetAppAWSMarketplaceListing(&operations.GetAppAWSMarketplaceListingParams{
		Context: ctx, AppID: appID,
	}, c.getOrgIDAuthInfo())
	if err != nil {
		return nil, err
	}
	return resp.Payload, nil
}

func (c *client) CreateAppAWSMarketplaceListing(ctx context.Context, appID string) (*models.AppAppAWSMarketplaceListing, error) {
	resp, err := c.genClient.Operations.CreateAppAWSMarketplaceListing(&operations.CreateAppAWSMarketplaceListingParams{
		Context: ctx, AppID: appID,
	}, c.getOrgIDAuthInfo())
	if err != nil {
		return nil, err
	}
	return resp.Payload, nil
}

func (c *client) PublishAppAWSMarketplaceListing(ctx context.Context, appID string) (*models.AppAppAWSMarketplaceListing, error) {
	resp, err := c.genClient.Operations.PublishAppAWSMarketplaceListing(&operations.PublishAppAWSMarketplaceListingParams{
		Context: ctx, AppID: appID,
	}, c.getOrgIDAuthInfo())
	if err != nil {
		return nil, err
	}
	return resp.Payload, nil
}

func (c *client) GetAppAWSMarketplaceTemplateRevisions(ctx context.Context, appID string) ([]*models.AppAppAWSMarketplaceTemplateRevision, error) {
	resp, err := c.genClient.Operations.GetAppAWSMarketplaceTemplateRevisions(&operations.GetAppAWSMarketplaceTemplateRevisionsParams{
		Context: ctx, AppID: appID,
	}, c.getOrgIDAuthInfo())
	if err != nil {
		return nil, err
	}
	return resp.Payload, nil
}

func (c *client) RetireAppAWSMarketplaceTemplateRevision(ctx context.Context, appID, revisionID string) (*models.AppAppAWSMarketplaceTemplateRevision, error) {
	resp, err := c.genClient.Operations.RetireAppAWSMarketplaceTemplateRevision(&operations.RetireAppAWSMarketplaceTemplateRevisionParams{
		Context: ctx, AppID: appID, RevisionID: revisionID,
	}, c.getOrgIDAuthInfo())
	if err != nil {
		return nil, err
	}
	return resp.Payload, nil
}

func (c *client) GetInstallAWSMarketplaceTemplate(ctx context.Context, installID string) (*models.ServiceAWSMarketplaceInstallTemplate, error) {
	resp, err := c.genClient.Operations.GetInstallAWSMarketplaceTemplate(&operations.GetInstallAWSMarketplaceTemplateParams{
		Context: ctx, InstallID: installID,
	}, c.getOrgIDAuthInfo())
	if err != nil {
		return nil, err
	}
	return resp.Payload, nil
}

func (c *client) EnrollAWSMarketplaceSubscription(ctx context.Context, appID string, req *models.ServiceEnrollAWSMarketplaceSubscriptionRequest) (*models.ServiceAWSMarketplaceEnrollment, error) {
	resp, err := c.genClient.Operations.EnrollAWSMarketplaceSubscription(&operations.EnrollAWSMarketplaceSubscriptionParams{
		Context: ctx, AppID: appID, Req: req,
	}, c.getOrgIDAuthInfo())
	if err != nil {
		return nil, err
	}
	return resp.Payload, nil
}

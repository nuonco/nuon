package nuon

import (
	"context"
	"io"

	"github.com/nuonco/nuon/sdks/nuon-go/client/operations"
	"github.com/nuonco/nuon/sdks/nuon-go/models"
)

func (c *client) GetAppConfigAWSMarketplacePackage(ctx context.Context, appID, configID, bucket, region, keyPrefix string, w io.Writer) error {
	params := &operations.GetAppConfigAWSMarketplacePackageParams{
		Context: ctx, AppID: appID, ConfigID: configID, S3BucketName: bucket, S3BucketRegion: region,
	}
	if keyPrefix != "" {
		params.S3KeyPrefix = &keyPrefix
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

func (c *client) GetAppAWSMarketplaceChangeSet(ctx context.Context, appID, changeSetID string) (*models.AwsmarketplaceChangeSet, error) {
	resp, err := c.genClient.Operations.GetAppAWSMarketplaceChangeSet(&operations.GetAppAWSMarketplaceChangeSetParams{
		Context: ctx, AppID: appID, ChangeSetID: changeSetID,
	}, c.getOrgIDAuthInfo())
	if err != nil {
		return nil, err
	}
	return resp.Payload, nil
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

func (c *client) EnrollAWSMarketplaceSubscription(ctx context.Context, appID string, req *models.ServiceEnrollAWSMarketplaceSubscriptionRequest) (*models.ServiceAWSMarketplaceEnrollment, error) {
	resp, err := c.genClient.Operations.EnrollAWSMarketplaceSubscription(&operations.EnrollAWSMarketplaceSubscriptionParams{
		Context: ctx, AppID: appID, Req: req,
	}, c.getOrgIDAuthInfo())
	if err != nil {
		return nil, err
	}
	return resp.Payload, nil
}

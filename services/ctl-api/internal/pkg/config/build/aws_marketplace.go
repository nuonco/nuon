package build

import (
	"errors"

	"github.com/lib/pq"

	"github.com/nuonco/nuon/pkg/config"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
)

func AWSMarketplaceConfig(mp *config.AWSMarketplaceConfig, appID, appConfigID string) (*app.AppAWSMarketplaceConfig, error) {
	if mp == nil {
		return nil, errors.New("aws marketplace config is required")
	}
	if err := mp.Validate(); err != nil {
		return nil, err
	}
	return &app.AppAWSMarketplaceConfig{
		AppID:                   appID,
		AppConfigID:             appConfigID,
		SaaSProductID:           mp.SaaSProductID,
		ContainerProductID:      mp.ContainerProductID,
		DeliveryOptionID:        mp.DeliveryOptionID,
		SellerCloudConnectionID: mp.SellerCloudConnectionID,
		RepositoryPrefix:        mp.RepositoryPrefix,
		PackageBucketName:       mp.PackageBucketName,
		PackageBucketRegion:     mp.PackageBucketRegion,
		DirectECRPull:           mp.DirectECRPull,
		AutoPublishTemplates:    mp.AutoPublishTemplates,
		BuyerInputs:             pq.StringArray(mp.BuyerInputs),
		GracePeriod:             mp.GracePeriod,
		ListingBranch:           mp.ListingBranch,
		LaunchInputs:            pq.StringArray(mp.LaunchInputs),
		ResourceTagDomain:       mp.ResourceTagDomain,
		FulfillmentURL:          mp.FulfillmentURL,
		LaunchURL:               mp.LaunchURL,
		StackInputDefaults:      mp.StackInputDefaults,
		WorkloadBoundaries:      mp.WorkloadBoundaries,
		Listing:                 mp.Listing,
	}, nil
}

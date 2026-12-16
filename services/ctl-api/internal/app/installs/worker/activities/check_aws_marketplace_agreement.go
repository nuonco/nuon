package activities

import (
	"context"
	"errors"
	"fmt"

	"gorm.io/gorm"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/installs/helpers"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/awsmarketplace"
)

type CheckAWSMarketplaceAgreementRequest struct {
	InstallID string `validate:"required"`
}

type CheckAWSMarketplaceAgreementResponse struct {
	Result string `json:"result"`
	Status string `json:"status,omitempty"`
}

// CheckAWSMarketplaceAgreement reads the install's agreement back from AWS and,
// when it has ended, runs the same suspension and grace scheduling as the
// agreement ended event. It catches agreements whose event never arrived.
//
// @temporal-gen-v2 activity
// @start-to-close-timeout 1m
// @max-retries 3
func (a *Activities) CheckAWSMarketplaceAgreement(ctx context.Context, req CheckAWSMarketplaceAgreementRequest) (*CheckAWSMarketplaceAgreementResponse, error) {
	var install app.Install
	if err := a.db.WithContext(ctx).Where(app.Install{ID: req.InstallID}).First(&install).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return &CheckAWSMarketplaceAgreementResponse{Result: "no-install"}, nil
		}
		return nil, fmt.Errorf("unable to get install: %w", err)
	}
	agreementID := install.Labels[app.InstallLabelAgreementID]
	if !app.IsAWSMarketplaceInstall(&install) || agreementID == "" {
		return &CheckAWSMarketplaceAgreementResponse{Result: "not-marketplace"}, nil
	}
	enabled, err := a.features.OrgHasFeature(ctx, install.OrgID, app.OrgFeatureAWSMarketplace)
	if err != nil {
		return nil, fmt.Errorf("unable to check aws-marketplace feature: %w", err)
	}
	if !enabled {
		return &CheckAWSMarketplaceAgreementResponse{Result: "feature-disabled"}, nil
	}

	cfg, err := a.helpers.LatestMarketplaceConfig(ctx, install.AppID)
	if err != nil {
		return nil, err
	}
	seller, err := a.helpers.MarketplaceSeller(ctx, cfg.OrgID, cfg.SellerCloudConnectionID)
	if err != nil {
		return nil, err
	}
	agreement, err := seller.DescribeAgreement(ctx, agreementID)
	if err != nil {
		return nil, err
	}
	if !awsmarketplace.IsEndedStatus(agreement.Status) {
		if helpers.MarketplaceAgreementEnded(&install) {
			if err := a.helpers.ReactivateMarketplaceInstall(ctx, &install, agreementID, agreement.Status); err != nil {
				return nil, err
			}
			return &CheckAWSMarketplaceAgreementResponse{Result: "reactivated", Status: agreement.Status}, nil
		}
		return &CheckAWSMarketplaceAgreementResponse{Result: "active", Status: agreement.Status}, nil
	}
	// Suspension and grace scheduling are separate writes, so a suspended
	// install may still be missing its grace emitter, or have one that fired
	// without starting the teardown.
	result, err := a.helpers.EndMarketplaceAgreement(ctx, &install, cfg, agreementID, agreement.Status)
	if err != nil {
		return nil, err
	}
	return &CheckAWSMarketplaceAgreementResponse{Result: result, Status: agreement.Status}, nil
}

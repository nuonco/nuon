package helpers

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/pkg/aws/credentials"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/awsmarketplace"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/awsmarketplace/listings"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/features"
)

var NewMarketplaceSeller = awsmarketplace.NewSeller

func (h *Helpers) RequireAWSMarketplace(ctx context.Context, orgID string) error {
	enabled, err := h.featuresClient.OrgHasFeature(ctx, orgID, app.OrgFeatureAWSMarketplace)
	if err != nil {
		return fmt.Errorf("unable to check aws-marketplace feature: %w", err)
	}
	if !enabled {
		return features.ErrFeatureNotEnabled(app.OrgFeatureAWSMarketplace)
	}
	return nil
}

func (h *Helpers) MarketplaceSeller(ctx context.Context, orgID, connectionID string) (awsmarketplace.Seller, error) {
	cfg, err := h.MarketplaceSellerAWSConfig(ctx, orgID, connectionID)
	if err != nil {
		return nil, err
	}
	return NewMarketplaceSeller(cfg), nil
}

func (h *Helpers) MarketplaceSellerAWSConfig(ctx context.Context, orgID, connectionID string) (aws.Config, error) {
	if h.cloudConnectionsHelpers == nil {
		return aws.Config{}, fmt.Errorf("cloud connections are unavailable")
	}
	if err := h.RequireAWSMarketplace(ctx, orgID); err != nil {
		return aws.Config{}, err
	}
	var connection app.CloudConnection
	if err := h.db.WithContext(ctx).
		Where(app.CloudConnection{ID: connectionID, OrgID: orgID}).
		First(&connection).Error; err != nil {
		return aws.Config{}, fmt.Errorf("unable to get seller cloud connection %s: %w", connectionID, err)
	}
	if connection.Preset != app.CloudConnectionPresetAWSMarketplaceSeller {
		return aws.Config{}, fmt.Errorf("cloud connection %s is not an aws-marketplace-seller connection", connectionID)
	}
	creds, err := h.cloudConnectionsHelpers.Credentials(ctx, &connection, "nuon-aws-marketplace")
	if err != nil {
		return aws.Config{}, fmt.Errorf("unable to assume seller role: %w", err)
	}
	cfg, err := credentials.Fetch(ctx, creds)
	if err != nil {
		return aws.Config{}, fmt.Errorf("unable to load seller credentials: %w", err)
	}
	return cfg, nil
}

// LatestMarketplaceConfig returns the AWS Marketplace settings from the app's
// current config when it declares a SaaS product and seller connection.
func (h *Helpers) LatestMarketplaceConfig(ctx context.Context, appID string) (*app.AppAWSMarketplaceConfig, error) {
	cfg, err := listings.CurrentConfig(ctx, h.db, appID)
	if err != nil {
		return nil, err
	}
	if cfg.SaaSProductID == "" || cfg.SellerCloudConnectionID == "" {
		return nil, fmt.Errorf("app %s has no aws_marketplace config with a saas_product_id and seller_cloud_connection_id: %w", appID, gorm.ErrRecordNotFound)
	}
	return cfg, nil
}

// MarketplaceConfigsForProduct returns the current Marketplace config of each
// app that sells the product. More than one org can claim a product ID, so
// callers confirm ownership with the seller APIs before acting.
func (h *Helpers) MarketplaceConfigsForProduct(ctx context.Context, productID string) ([]*app.AppAWSMarketplaceConfig, error) {
	if productID == "" {
		return nil, nil
	}
	var appIDs []string
	if err := h.db.WithContext(ctx).
		Model(&app.AppAWSMarketplaceConfig{}).
		Where(app.AppAWSMarketplaceConfig{SaaSProductID: productID}).
		Distinct("app_id").
		Pluck("app_id", &appIDs).Error; err != nil {
		return nil, fmt.Errorf("unable to find apps for product %s: %w", productID, err)
	}
	var out []*app.AppAWSMarketplaceConfig
	for _, appID := range appIDs {
		cfg, err := h.LatestMarketplaceConfig(ctx, appID)
		if err != nil || cfg.SaaSProductID != productID {
			continue
		}
		out = append(out, cfg)
	}
	return out, nil
}

func (h *Helpers) MarketplaceInstallByAgreement(ctx context.Context, orgID, agreementID string) (*app.Install, error) {
	var install app.Install
	if err := h.db.WithContext(ctx).
		Where(app.Install{OrgID: orgID}).
		Where("labels->>? = ?", app.InstallLabelAgreementID, agreementID).
		Preload("AWSAccount").
		First(&install).Error; err != nil {
		return nil, err
	}
	return &install, nil
}

func MarketplaceInstallLabels(agreementID, accountID, status string) map[string]string {
	return map[string]string{
		app.InstallLabelAWSMarketplace:  "true",
		app.InstallLabelAgreementID:     agreementID,
		app.InstallLabelBuyerAccountID:  accountID,
		app.InstallLabelAgreementStatus: strings.ToLower(status),
	}
}

// SuspendMarketplaceInstall stops automatic approvals so nothing new is applied
// in the buyer's account after their agreement ends.
func (h *Helpers) SuspendMarketplaceInstall(ctx context.Context, install *app.Install, status string) error {
	if _, saved := install.Labels[app.InstallLabelPreSuspendApproval]; !saved {
		var cfg app.InstallConfig
		err := h.db.WithContext(ctx).Where(app.InstallConfig{InstallID: install.ID}).First(&cfg).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return fmt.Errorf("unable to get install config: %w", err)
		}
		if cfg.ApprovalOption != "" {
			install.Labels.Merge(map[string]string{app.InstallLabelPreSuspendApproval: string(cfg.ApprovalOption)})
		}
	}
	if err := h.db.WithContext(ctx).
		Model(&app.InstallConfig{}).
		Where(app.InstallConfig{InstallID: install.ID}).
		Update("approval_option", app.InstallApprovalOptionPrompt).Error; err != nil {
		return fmt.Errorf("unable to set install approval option: %w", err)
	}
	return h.SetMarketplaceAgreementStatus(ctx, install, status)
}

func (h *Helpers) RecordMarketplaceLicenseARN(ctx context.Context, install *app.Install, licenseARN string) error {
	if licenseARN == "" || (install.AWSMarketplaceLicenseARN != nil && *install.AWSMarketplaceLicenseARN == licenseARN) {
		return nil
	}
	if err := h.db.WithContext(ctx).
		Model(&app.Install{}).
		Where(app.Install{ID: install.ID, OrgID: install.OrgID}).
		Update("aws_marketplace_license_arn", licenseARN).Error; err != nil {
		return fmt.Errorf("unable to record license arn: %w", err)
	}
	install.AWSMarketplaceLicenseARN = &licenseARN
	return nil
}

func (h *Helpers) SetMarketplaceAgreementStatus(ctx context.Context, install *app.Install, status string) error {
	install.Labels.Merge(map[string]string{app.InstallLabelAgreementStatus: strings.ToLower(status)})
	if err := h.db.WithContext(ctx).Model(install).Select("labels").Updates(install).Error; err != nil {
		return fmt.Errorf("unable to update install labels: %w", err)
	}
	return nil
}

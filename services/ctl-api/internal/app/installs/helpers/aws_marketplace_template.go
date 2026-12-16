package helpers

import (
	"context"
	"fmt"
	"time"

	"go.uber.org/zap"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/awsmarketplace"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/awsmarketplace/listings"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/stacks/cloudformation"
)

func (h *Helpers) RecordMarketplaceTemplate(ctx context.Context, installID string, req map[string]any) error {
	keyPrefix, _ := req[cloudformation.MarketplaceTemplateKeyPrefixProp].(string)
	if keyPrefix == "" {
		return nil
	}
	if installID == "" {
		return fmt.Errorf("install ID is required")
	}
	reported := &app.InstallAWSMarketplaceTemplate{KeyPrefix: keyPrefix, ReportedAt: time.Now().UTC()}
	stackID, _ := req[cloudformation.MarketplaceStackIDProp].(string)
	region, _ := req["region"].(string)
	if validStackLocation(stackID, region) {
		reported.StackID, reported.Region = stackID, region
	} else {
		h.l.Warn("ignoring invalid aws marketplace stack location from phone home",
			zap.String("install_id", installID),
			zap.String("stack_id", stackID),
			zap.String("region", region))
	}

	var install app.Install
	res := h.db.WithContext(ctx).Select("id", "app_id").Where(app.Install{ID: installID}).Limit(1).Find(&install)
	if res.Error != nil {
		return fmt.Errorf("unable to get install %s: %w", installID, res.Error)
	}
	if res.RowsAffected == 0 {
		return nil
	}
	revs, err := listings.Revisions(ctx, h.db, install.AppID)
	if err != nil {
		return err
	}
	if rev := listings.MatchRevision(revs, keyPrefix); rev != nil {
		reported.RevisionID = rev.ID
	}
	if err := h.db.WithContext(ctx).Model(&app.Install{ID: installID}).
		Update("aws_marketplace_template", reported).Error; err != nil {
		return fmt.Errorf("unable to record aws marketplace template of install %s: %w", installID, err)
	}
	return nil
}

// validStackLocation rejects a phone-home stack ID or region that is malformed
// or inconsistent, because both end up in the console link of the stack update
// URL.
func validStackLocation(stackID, region string) bool {
	if region != "" && !awsmarketplace.ValidRegion(region) {
		return false
	}
	if stackID == "" {
		return true
	}
	stack, ok := awsmarketplace.ParseStackARN(stackID)
	return ok && (region == "" || region == stack.Region)
}

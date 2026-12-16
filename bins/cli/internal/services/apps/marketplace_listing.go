package apps

import (
	"context"
	"fmt"
	"time"

	"github.com/nuonco/nuon/bins/cli/internal/ui"
	"github.com/nuonco/nuon/bins/cli/internal/ui/bubbles"
	"github.com/nuonco/nuon/sdks/nuon-go/models"
)

func (s *Service) MarketplaceListingCreate(ctx context.Context, appID string, wait bool, timeout time.Duration, asJSON bool) error {
	appID, err := s.bundleAppID(ctx, appID)
	if err != nil {
		return ui.PrintError(err)
	}
	listing, err := s.api.CreateAppAWSMarketplaceListing(ctx, appID)
	if err != nil {
		return ui.PrintError(err)
	}
	if !wait {
		if asJSON {
			ui.PrintJSON(listing)
			return nil
		}
		renderManagedListing(listing)
		ui.Printf("\nAWS Marketplace scans the Quick Launch template before the product exists, which takes about 15 minutes.\nStatus: nuon marketplace listing status --app-id %s\n", appID)
		return nil
	}
	if cs, err := s.waitMarketplaceChangeSet(ctx, appID, listing.CreateChangeSetID, timeout, asJSON); err != nil {
		if cs != nil && !asJSON {
			_ = renderChangeSet(cs, false)
		}
		return ui.PrintError(err)
	}
	return s.MarketplaceListingStatus(ctx, appID, asJSON)
}

func (s *Service) MarketplaceListingStatus(ctx context.Context, appID string, asJSON bool) error {
	appID, err := s.bundleAppID(ctx, appID)
	if err != nil {
		return ui.PrintError(err)
	}
	out, err := s.api.GetAppAWSMarketplaceListing(ctx, appID)
	if err != nil {
		return ui.PrintError(err)
	}
	if asJSON {
		ui.PrintJSON(out)
		return nil
	}
	rows := [][]string{
		{"status", out.Status},
		{"description", out.StatusDescription},
		{"product", out.SaasProductID},
		{"title", out.ProductTitle},
		{"visibility", out.Visibility},
	}
	managed := out.ManagedListing.AppAppAWSMarketplaceListing
	if managed.ID != "" {
		rows = append(rows,
			[]string{"managed by nuon", managed.Status},
			[]string{"offer", managed.OfferID},
			[]string{"quick launch option", managed.QuickLaunchDeliveryOptionID},
		)
		if managed.StatusDescription != "" {
			rows = append(rows, []string{"listing status", managed.StatusDescription})
		}
	}
	if cs := out.LatestChangeSet; cs != nil {
		rows = append(rows, []string{"latest change set", fmt.Sprintf("%s (%s, %s)", cs.ChangeSetID, cs.Kind, cs.Status)})
		for _, f := range cs.Findings {
			rows = append(rows, []string{"finding", f.Message})
		}
	}
	for _, d := range out.Drift {
		rows = append(rows, []string{"drift " + d.Field, fmt.Sprintf("expected %q, live %q", d.Expected, d.Live)})
	}
	ui.NewGetView().Render(rows)

	switch {
	case managed.ID == "" && out.ListingConfigured && out.SaasProductID == "":
		ui.Printf("\nCreate the listing from the app config: nuon marketplace listing create --app-id %s\n", appID)
	case managed.ID != "" && len(out.Drift) > 0:
		ui.PrintLn("\nThe next app sync brings the listing back in line with config.")
	case managed.ID != "" && managed.Status == "limited":
		ui.Printf("\nThe listing is visible only to the allowlist. To open it to all buyers, set visibility = \"public\", sync, then run: nuon marketplace listing publish --app-id %s\n", appID)
	}
	return nil
}

func (s *Service) MarketplaceListingPublish(ctx context.Context, appID string, skipConfirm, asJSON bool) error {
	appID, err := s.bundleAppID(ctx, appID)
	if err != nil {
		return ui.PrintError(err)
	}
	if !skipConfirm {
		ok, err := bubbles.ShowConfirmDialog(
			"Ask AWS Marketplace to make this listing public? AWS reviews the request, which can take several days, and any AWS account can subscribe once it is approved.",
			s.cfg.Interactive,
		)
		if err != nil {
			return ui.PrintError(err)
		}
		if !ok {
			return nil
		}
	}
	listing, err := s.api.PublishAppAWSMarketplaceListing(ctx, appID)
	if err != nil {
		return ui.PrintError(err)
	}
	if asJSON {
		ui.PrintJSON(listing)
		return nil
	}
	renderManagedListing(listing)
	ui.Printf("\nThe publish request is submitted. The listing stays limited to the allowlist until AWS approves it.\nStatus: nuon marketplace listing status --app-id %s\n", appID)
	return nil
}

func renderManagedListing(l *models.AppAppAWSMarketplaceListing) {
	ui.NewGetView().Render([][]string{
		{"status", l.Status},
		{"product", l.SaasProductID},
		{"offer", l.OfferID},
		{"create change set", l.CreateChangeSetID},
		{"publish requested", fmt.Sprint(l.PublishRequested)},
	})
}

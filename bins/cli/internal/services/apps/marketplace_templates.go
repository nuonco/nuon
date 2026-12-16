package apps

import (
	"context"
	"fmt"

	"github.com/nuonco/nuon/bins/cli/internal/ui"
	"github.com/nuonco/nuon/bins/cli/internal/ui/bubbles"
	"github.com/nuonco/nuon/sdks/nuon-go/models"
)

func (s *Service) MarketplaceTemplates(ctx context.Context, appID string, asJSON bool) error {
	appID, err := s.bundleAppID(ctx, appID)
	if err != nil {
		return ui.PrintError(err)
	}
	revs, err := s.api.GetAppAWSMarketplaceTemplateRevisions(ctx, appID)
	if err != nil {
		return ui.PrintError(err)
	}
	if asJSON {
		ui.PrintJSON(revs)
		return nil
	}
	if len(revs) == 0 {
		ui.PrintLn("No Quick Launch template revisions yet.")
		return nil
	}
	rows := [][]string{{"ID", "TITLE", "STATUS", "INSTALLS", "CREATED"}}
	for _, r := range revs {
		status := r.Status
		if r.Newest {
			status += " (newest)"
		}
		rows = append(rows, []string{r.ID, r.Title, status, fmt.Sprint(r.InstallCount), r.CreatedAt})
	}
	ui.NewListView().Render(rows)
	return nil
}

func (s *Service) MarketplaceTemplateRetire(ctx context.Context, appID, revisionID string, skipConfirm, asJSON bool) error {
	appID, err := s.bundleAppID(ctx, appID)
	if err != nil {
		return ui.PrintError(err)
	}
	if !skipConfirm {
		ok, err := bubbles.ShowConfirmDialog(
			fmt.Sprintf("Retire Quick Launch template revision %s? Buyers can no longer launch or update stacks from it.", revisionID),
			s.cfg.Interactive,
		)
		if err != nil {
			return ui.PrintError(err)
		}
		if !ok {
			return nil
		}
	}
	rev, err := s.api.RetireAppAWSMarketplaceTemplateRevision(ctx, appID, revisionID)
	if err != nil {
		return ui.PrintError(err)
	}
	if asJSON {
		ui.PrintJSON(rev)
		return nil
	}
	renderTemplateRevision(rev)
	ui.Printf("\nAWS Marketplace is removing the template.\nStatus: nuon marketplace change-set %s --app-id %s\n", rev.RetireChangeSetID, appID)
	return nil
}

func renderTemplateRevision(r *models.AppAppAWSMarketplaceTemplateRevision) {
	ui.NewGetView().Render([][]string{
		{"id", r.ID},
		{"title", r.Title},
		{"status", r.Status},
		{"retire change set", r.RetireChangeSetID},
	})
}

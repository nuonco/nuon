package apps

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/nuonco/nuon/bins/cli/internal/ui"
	"github.com/nuonco/nuon/bins/cli/internal/ui/bubbles"
	"github.com/nuonco/nuon/sdks/nuon-go"
	"github.com/nuonco/nuon/sdks/nuon-go/models"
)

const marketplaceChangeSetPollInterval = 15 * time.Second

func (s *Service) marketplaceConfigID(ctx context.Context, appID, configID string) (string, error) {
	if configID != "" {
		return configID, nil
	}
	cfg, err := s.api.GetAppLatestConfig(ctx, appID)
	if err != nil {
		return "", err
	}
	if cfg.Status != "active" {
		return "", &ui.CLIUserError{Msg: fmt.Sprintf("latest config %s has status %s; sync it successfully or pass --config-id", cfg.ID, cfg.Status)}
	}
	return cfg.ID, nil
}

func (s *Service) MarketplacePackage(ctx context.Context, appID, configID, bucket, region, prefix, agreementCheckURL, file string, force, asJSON bool) error {
	appID, err := s.bundleAppID(ctx, appID)
	if err != nil {
		return ui.PrintError(err)
	}
	configID, err = s.marketplaceConfigID(ctx, appID, configID)
	if err != nil {
		return ui.PrintError(err)
	}
	if file == "" {
		file = configID + "-aws-marketplace.zip"
	}
	flags := os.O_WRONLY | os.O_CREATE | os.O_EXCL
	if force {
		flags = os.O_WRONLY | os.O_CREATE | os.O_TRUNC
	}
	f, err := os.OpenFile(file, flags, 0o644)
	if err != nil {
		if errors.Is(err, os.ErrExist) {
			return ui.PrintError(&ui.CLIUserError{Msg: fmt.Sprintf("%s already exists; pass --force to replace it", file)})
		}
		return ui.PrintError(err)
	}
	if err := s.api.GetAppConfigAWSMarketplacePackage(ctx, appID, configID, bucket, region, prefix, agreementCheckURL, f); err != nil {
		f.Close()
		os.Remove(file)
		return ui.PrintError(err)
	}
	if err := f.Close(); err != nil {
		return ui.PrintError(err)
	}
	if asJSON {
		ui.PrintJSON(map[string]string{"app_id": appID, "config_id": configID, "file": file})
		return nil
	}
	ui.PrintLn(fmt.Sprintf("Wrote %s. Upload its contents to s3://%s/%s, then submit template.json to AWS Marketplace.", file, bucket, prefix))
	return nil
}

func (s *Service) MarketplaceStage(ctx context.Context, appID, configID string, req *models.ServiceStageAWSMarketplacePackageRequest, asJSON bool) error {
	appID, err := s.bundleAppID(ctx, appID)
	if err != nil {
		return ui.PrintError(err)
	}
	configID, err = s.marketplaceConfigID(ctx, appID, configID)
	if err != nil {
		return ui.PrintError(err)
	}
	staged, err := s.api.StageAppConfigAWSMarketplacePackage(ctx, appID, configID, req)
	if err != nil {
		return ui.PrintError(err)
	}
	if asJSON {
		ui.PrintJSON(staged)
		return nil
	}
	rows := [][]string{
		{"changed", fmt.Sprint(staged.Changed)},
		{"hash", staged.Hash},
		{"previous hash", staged.PreviousHash},
		{"template url", staged.TemplateURL},
	}
	if staged.ChangeSetID != "" {
		rows = append(rows, []string{"change set", staged.ChangeSetID}, []string{"delivery option", staged.DeliveryOptionID})
	}
	ui.NewGetView().Render(rows)
	switch {
	case staged.ChangeSetID != "":
		ui.Printf("\nAWS Marketplace reviews the change set before buyers see the new template.\nStatus: nuon marketplace change-set %s --app-id %s --wait\n", staged.ChangeSetID, appID)
	case !req.Submit:
		if !staged.Changed && !req.Force {
			ui.PrintLn("\nThe stack has not changed since the last staged package, so nothing was uploaded.")
		}
		ui.Printf("\nSubmit it to AWS Marketplace: nuon marketplace stage --app-id %s --config-id %s --submit\n", appID, configID)
	}
	return nil
}

func (s *Service) MarketplaceRelease(ctx context.Context, appID string, req *models.ServiceCreateAWSMarketplaceContainerVersionRequest, wait bool, timeout time.Duration, asJSON bool) error {
	appID, err := s.bundleAppID(ctx, appID)
	if err != nil {
		return ui.PrintError(err)
	}
	cs, err := s.api.CreateAppAWSMarketplaceContainerVersion(ctx, appID, req)
	if err != nil {
		return ui.PrintError(err)
	}
	if !wait {
		if err := renderChangeSet(cs, asJSON); err != nil {
			return err
		}
		if !asJSON {
			ui.Printf("\nAWS Marketplace scans the images before the version is available.\nStatus: nuon marketplace change-set %s --app-id %s --wait\n", cs.ID, appID)
		}
		return nil
	}
	return s.waitAndRenderMarketplaceChangeSet(ctx, appID, cs.ID, timeout, asJSON)
}

func (s *Service) MarketplaceChangeSet(ctx context.Context, appID, changeSetID string, wait bool, timeout time.Duration, asJSON bool) error {
	appID, err := s.bundleAppID(ctx, appID)
	if err != nil {
		return ui.PrintError(err)
	}
	if wait {
		return s.waitAndRenderMarketplaceChangeSet(ctx, appID, changeSetID, timeout, asJSON)
	}
	cs, err := s.api.GetAppAWSMarketplaceChangeSet(ctx, appID, changeSetID)
	if err != nil {
		return ui.PrintError(err)
	}
	return renderChangeSet(cs, asJSON)
}

func (s *Service) waitAndRenderMarketplaceChangeSet(ctx context.Context, appID, changeSetID string, timeout time.Duration, asJSON bool) error {
	cs, err := s.waitMarketplaceChangeSet(ctx, appID, changeSetID, timeout, asJSON)
	if err != nil {
		if cs != nil && !asJSON {
			_ = renderChangeSet(cs, false)
		}
		return ui.PrintError(err)
	}
	return renderChangeSet(cs, asJSON)
}

// waitMarketplaceChangeSet only reports progress on the spinner and returns the
// final change set; the caller owns stdout. A change set that ends in a state
// other than SUCCEEDED is returned together with an error.
func (s *Service) waitMarketplaceChangeSet(ctx context.Context, appID, changeSetID string, timeout time.Duration, quiet bool) (*models.AwsmarketplaceChangeSet, error) {
	if timeout <= 0 {
		return nil, &ui.CLIUserError{Msg: "timeout must be positive"}
	}
	pollCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	spinner := bubbles.NewSpinnerView(quiet, s.cfg.Interactive)
	spinner.Start("Waiting for change set " + changeSetID)
	ticker := time.NewTicker(marketplaceChangeSetPollInterval)
	defer ticker.Stop()
	for {
		cs, err := s.api.GetAppAWSMarketplaceChangeSet(pollCtx, appID, changeSetID)
		switch {
		case err == nil:
			spinner.Update(fmt.Sprintf("Change set %s: %s", changeSetID, cs.Status))
			if marketplaceChangeSetDone(cs.Status) {
				if cs.Status != "SUCCEEDED" {
					spinner.Fail(fmt.Errorf("change set %s", strings.ToLower(cs.Status)))
					return cs, fmt.Errorf("change set %s ended %s: %s", changeSetID, cs.Status, cs.FailureDescription)
				}
				spinner.Success("Change set succeeded")
				return cs, nil
			}
		case marketplaceClientError(err):
			spinner.Fail(err)
			return nil, err
		}
		select {
		case <-pollCtx.Done():
			if ctx.Err() != nil {
				spinner.Fail(ctx.Err())
				return nil, ctx.Err()
			}
			spinner.Fail(fmt.Errorf("timed out"))
			return nil, fmt.Errorf("change set %s did not finish within %s; it keeps running in AWS Marketplace", changeSetID, timeout)
		case <-ticker.C:
		}
	}
}

func marketplaceClientError(err error) bool {
	return nuon.IsBadRequest(err) || nuon.IsUnauthorized(err) || nuon.IsForbidden(err) || nuon.IsNotFound(err)
}

func marketplaceChangeSetDone(status string) bool {
	switch status {
	case "SUCCEEDED", "FAILED", "CANCELLED":
		return true
	}
	return false
}

func renderChangeSet(cs *models.AwsmarketplaceChangeSet, asJSON bool) error {
	if asJSON {
		ui.PrintJSON(cs)
		return nil
	}
	rows := [][]string{{"id", cs.ID}, {"name", cs.Name}, {"status", cs.Status}}
	if cs.FailureCode != "" {
		rows = append(rows, []string{"failure", cs.FailureCode + ": " + cs.FailureDescription})
	}
	for _, e := range cs.Errors {
		rows = append(rows, []string{"error", e})
	}
	ui.NewGetView().Render(rows)
	return nil
}

func (s *Service) MarketplaceEnroll(ctx context.Context, appID string, req *models.ServiceEnrollAWSMarketplaceSubscriptionRequest, asJSON bool) error {
	appID, err := s.bundleAppID(ctx, appID)
	if err != nil {
		return ui.PrintError(err)
	}
	enrollment, err := s.api.EnrollAWSMarketplaceSubscription(ctx, appID, req)
	if err != nil {
		return ui.PrintError(err)
	}
	if asJSON {
		ui.PrintJSON(enrollment)
		return nil
	}
	ui.NewGetView().Render([][]string{
		{"status", string(enrollment.Status)},
		{"install", enrollment.InstallID},
		{"buyer account", enrollment.AccountID},
		{"agreement", enrollment.AgreementID},
		{"region", enrollment.Region},
		{"stack name", enrollment.StackName},
		{"launch url", enrollment.LaunchURL},
	})
	return nil
}

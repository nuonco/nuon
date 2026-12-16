package activities

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"gorm.io/gorm"

	"github.com/nuonco/nuon/pkg/lifecyclephase"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/installs/helpers"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/account"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/awsmarketplace"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/catalog"
)

const orgForgetInstallSignalType = "org-forget-install"

type ExpireAWSMarketplaceAgreementAction string

const (
	ExpireAWSMarketplaceAgreementSkipped     ExpireAWSMarketplaceAgreementAction = "skipped"
	ExpireAWSMarketplaceAgreementReactivated ExpireAWSMarketplaceAgreementAction = "reactivated"
	ExpireAWSMarketplaceAgreementDeprovision ExpireAWSMarketplaceAgreementAction = "deprovision"
	ExpireAWSMarketplaceAgreementForgotten   ExpireAWSMarketplaceAgreementAction = "forgotten"
)

type ExpireAWSMarketplaceAgreementRequest struct {
	InstallID   string `validate:"required"`
	AgreementID string `validate:"required"`
}

type ExpireAWSMarketplaceAgreementResponse struct {
	Action     ExpireAWSMarketplaceAgreementAction `json:"action"`
	Status     string                              `json:"status"`
	WorkflowID string                              `json:"workflow_id,omitempty"`
}

// ExpireAWSMarketplaceAgreement runs when an ended agreement's grace period is
// over. It rechecks the agreement with AWS first. An install whose stack was
// never launched is forgotten; any other install is torn down, so buyer
// resources are never left running without a record to remove them. Every step
// is safe to repeat on retry.
//
// @temporal-gen-v2 activity
// @start-to-close-timeout 2m
// @max-retries 5
func (a *Activities) ExpireAWSMarketplaceAgreement(ctx context.Context, req ExpireAWSMarketplaceAgreementRequest) (*ExpireAWSMarketplaceAgreementResponse, error) {
	var install app.Install
	if err := a.db.WithContext(ctx).Unscoped().Where(app.Install{ID: req.InstallID}).First(&install).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return &ExpireAWSMarketplaceAgreementResponse{Action: ExpireAWSMarketplaceAgreementSkipped}, nil
		}
		return nil, fmt.Errorf("unable to get install: %w", err)
	}
	if install.Labels[app.InstallLabelAgreementID] != req.AgreementID {
		return &ExpireAWSMarketplaceAgreementResponse{Action: ExpireAWSMarketplaceAgreementSkipped}, nil
	}
	if install.DeletedAt != 0 {
		if install.Labels[marketplaceForgottenLabel] == "" {
			return &ExpireAWSMarketplaceAgreementResponse{Action: ExpireAWSMarketplaceAgreementSkipped}, nil
		}
		if err := a.enqueueOrgForgetInstall(ctx, &install); err != nil {
			return nil, err
		}
		return &ExpireAWSMarketplaceAgreementResponse{Action: ExpireAWSMarketplaceAgreementForgotten}, nil
	}

	if wf, err := a.helpers.MarketplaceDeprovisionWorkflow(ctx, &install, req.AgreementID); err != nil {
		return nil, err
	} else if wf != nil {
		if err := a.helpers.DeleteMarketplaceAgreementCheck(ctx, install.ID); err != nil {
			return nil, err
		}
		return &ExpireAWSMarketplaceAgreementResponse{Action: ExpireAWSMarketplaceAgreementDeprovision, WorkflowID: wf.ID}, nil
	}

	cfg, err := a.helpers.LatestMarketplaceConfig(ctx, install.AppID)
	if err != nil {
		return nil, err
	}
	seller, err := a.helpers.MarketplaceSeller(ctx, cfg.OrgID, cfg.SellerCloudConnectionID)
	if err != nil {
		return nil, err
	}
	agreement, err := seller.DescribeAgreement(ctx, req.AgreementID)
	if err != nil {
		return nil, err
	}
	resp := &ExpireAWSMarketplaceAgreementResponse{Status: agreement.Status}
	if !awsmarketplace.IsEndedStatus(agreement.Status) {
		if err := a.helpers.ReactivateMarketplaceInstall(ctx, &install, req.AgreementID, agreement.Status); err != nil {
			return nil, err
		}
		resp.Action = ExpireAWSMarketplaceAgreementReactivated
		return resp, nil
	}

	launched, err := a.marketplaceStackLaunched(ctx, &install)
	if err != nil {
		return nil, err
	}
	if launched {
		wf, err := a.deprovisionMarketplaceInstall(ctx, &install, req.AgreementID)
		if err != nil {
			return nil, err
		}
		if err := a.helpers.DeleteMarketplaceAgreementCheck(ctx, install.ID); err != nil {
			return nil, err
		}
		resp.Action = ExpireAWSMarketplaceAgreementDeprovision
		resp.WorkflowID = wf.ID
		return resp, nil
	}

	if err := a.forgetMarketplaceInstall(ctx, &install); err != nil {
		return nil, err
	}
	resp.Action = ExpireAWSMarketplaceAgreementForgotten
	return resp, nil
}

const marketplaceForgottenLabel = "nuon.co/forgotten-by"

// marketplaceStackLaunched reports whether the buyer ever launched the install's
// stack: its runner connected, or the stack phoned home at least once.
// runnerStatusesAfterLaunch are only reached once the buyer's stack has run, so
// the install has resources in the buyer's account to tear down.
var runnerStatusesAfterLaunch = map[app.RunnerStatus]bool{
	app.RunnerStatusAwaitingHeartbeat: true,
	app.RunnerStatusActive:            true,
	app.RunnerStatusOffline:           true,
	app.RunnerStatusDisabled:          true,
	app.RunnerStatusReprovisioning:    true,
	app.RunnerStatusDeprovisioning:    true,
	app.RunnerStatusDeprovisioned:     true,
}

func (a *Activities) marketplaceStackLaunched(ctx context.Context, install *app.Install) (bool, error) {
	var runners []app.Runner
	if err := a.db.WithContext(ctx).
		Joins("JOIN runner_groups ON runner_groups.id = runners.runner_group_id").
		Where("runner_groups.owner_id = ? AND runner_groups.owner_type = ? AND runner_groups.deleted_at = 0", install.ID, "installs").
		Where("runners.org_id = ?", install.OrgID).
		Order("runners.created_at desc").
		Limit(1).
		Find(&runners).Error; err != nil {
		return false, fmt.Errorf("unable to get install runner: %w", err)
	}
	if len(runners) > 0 && runnerStatusesAfterLaunch[runners[0].Status] {
		return true, nil
	}

	var runs int64
	if err := a.db.WithContext(ctx).
		Model(&app.InstallStackVersionRun{}).
		Joins("JOIN install_stack_versions ON install_stack_versions.id = install_stack_version_runs.install_stack_version_id").
		Where("install_stack_versions.install_id = ? AND install_stack_versions.org_id = ?", install.ID, install.OrgID).
		Count(&runs).Error; err != nil {
		return false, fmt.Errorf("unable to count install stack runs: %w", err)
	}
	return runs > 0, nil
}

func (a *Activities) deprovisionMarketplaceInstall(ctx context.Context, install *app.Install, agreementID string) (*app.Workflow, error) {
	// Approvals were switched to prompt when the agreement ended; the teardown
	// itself has to run unattended once the grace period is over.
	if err := a.db.WithContext(ctx).
		Model(&app.InstallConfig{}).
		Where(app.InstallConfig{InstallID: install.ID}).
		Update("approval_option", app.InstallApprovalOptionApproveAll).Error; err != nil {
		return nil, fmt.Errorf("unable to set install approval option: %w", err)
	}

	requestID, hash, err := helpers.MarketplaceDeprovisionRequest(agreementID)
	if err != nil {
		return nil, err
	}
	wf, created, err := a.helpers.RunIdempotentInstallWorkflow(ctx, helpers.IdempotentInstallWorkflowRequest{
		InstallID:             install.ID,
		WorkflowType:          app.WorkflowTypeDeprovision,
		Metadata:              map[string]string{"reason": "aws-marketplace-agreement-ended"},
		RequestID:             requestID,
		RequestHash:           hash,
		Operation:             "deprovision",
		QueueName:             helpers.InstallWorkflowsQueueName,
		SkipAppConfigConflict: true,
	}, nil)
	if err != nil {
		return nil, fmt.Errorf("unable to start deprovision: %w", err)
	}
	if created {
		lp := lifecyclephase.New(lifecyclephase.Deprovisioning, "Tearing down components and cloud resources")
		if err := a.db.WithContext(ctx).Model(&app.Install{ID: install.ID}).Updates(map[string]any{
			"lifecycle_phase": lp,
		}).Error; err != nil {
			return nil, fmt.Errorf("unable to set install lifecycle phase: %w", err)
		}
	}
	return wf, nil
}

func (a *Activities) forgetMarketplaceInstall(ctx context.Context, install *app.Install) error {
	install.Labels.Merge(map[string]string{marketplaceForgottenLabel: "aws-marketplace-agreement-ended"})
	if err := a.db.WithContext(ctx).Model(install).Select("labels").Updates(install).Error; err != nil {
		return fmt.Errorf("unable to update install labels: %w", err)
	}
	if err := a.helpers.DeleteMarketplaceAgreementCheck(ctx, install.ID); err != nil {
		return err
	}
	if err := a.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := account.New(account.Params{DB: tx}).DeleteInstallServiceAccounts(ctx, install.ID); err != nil {
			return fmt.Errorf("unable to delete install service accounts: %w", err)
		}
		return tx.Delete(&app.Install{ID: install.ID}).Error
	}); err != nil {
		return fmt.Errorf("unable to forget install: %w", err)
	}
	return a.enqueueOrgForgetInstall(ctx, install)
}

func (a *Activities) enqueueOrgForgetInstall(ctx context.Context, install *app.Install) error {
	sig, err := catalog.NewFromType(orgForgetInstallSignalType)
	if err != nil {
		return err
	}
	body, err := json.Marshal(map[string]string{"org_id": install.OrgID, "install_id": install.ID})
	if err != nil {
		return err
	}
	if err := json.Unmarshal(body, sig); err != nil {
		return err
	}
	if err := a.orgsHelpers.EnsureOrgQueue(ctx, install.OrgID); err != nil {
		return err
	}
	return a.runnersHelpers.EnqueueOrgSignal(ctx, install.OrgID, sig)
}

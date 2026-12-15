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
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/catalog"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/request"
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
// over. It rechecks the agreement with AWS first, then tears the install down
// if its runner ever connected, or forgets it if the stack was never launched.
//
// @temporal-gen-v2 activity
// @start-to-close-timeout 2m
// @max-retries 5
func (a *Activities) ExpireAWSMarketplaceAgreement(ctx context.Context, req ExpireAWSMarketplaceAgreementRequest) (*ExpireAWSMarketplaceAgreementResponse, error) {
	var install app.Install
	if err := a.db.WithContext(ctx).Where(app.Install{ID: req.InstallID}).First(&install).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return &ExpireAWSMarketplaceAgreementResponse{Action: ExpireAWSMarketplaceAgreementSkipped}, nil
		}
		return nil, fmt.Errorf("unable to get install: %w", err)
	}
	if install.Labels[app.InstallLabelAgreementID] != req.AgreementID {
		return &ExpireAWSMarketplaceAgreementResponse{Action: ExpireAWSMarketplaceAgreementSkipped}, nil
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
	if agreement.Active() {
		if err := a.helpers.SetMarketplaceAgreementStatus(ctx, &install, agreement.Status); err != nil {
			return nil, err
		}
		resp.Action = ExpireAWSMarketplaceAgreementReactivated
		return resp, nil
	}

	runnerActive, err := a.installRunnerActive(ctx, install.ID)
	if err != nil {
		return nil, err
	}
	if runnerActive {
		wf, err := a.deprovisionMarketplaceInstall(ctx, &install, req.AgreementID)
		if err != nil {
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

func (a *Activities) installRunnerActive(ctx context.Context, installID string) (bool, error) {
	var runners []app.Runner
	if err := a.db.WithContext(ctx).
		Joins("JOIN runner_groups ON runner_groups.id = runners.runner_group_id").
		Where("runner_groups.owner_id = ?", installID).
		Order("runners.created_at desc").
		Limit(1).
		Find(&runners).Error; err != nil {
		return false, fmt.Errorf("unable to get install runner: %w", err)
	}
	return len(runners) > 0 && runners[0].Status == app.RunnerStatusActive, nil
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

	requestID := "aws-marketplace-deprovision-" + agreementID
	hash, err := request.Hash(map[string]string{"agreement_id": agreementID})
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
		a.db.WithContext(ctx).Model(&app.Install{ID: install.ID}).Updates(map[string]any{
			"lifecycle_phase": lp,
		})
	}
	return wf, nil
}

func (a *Activities) forgetMarketplaceInstall(ctx context.Context, install *app.Install) error {
	install.Labels.Merge(map[string]string{"nuon.co/forgotten-by": "aws-marketplace-agreement-ended"})
	if err := a.db.WithContext(ctx).Model(install).Select("labels").Updates(install).Error; err != nil {
		return fmt.Errorf("unable to update install labels: %w", err)
	}
	if err := a.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := account.New(account.Params{DB: tx}).DeleteInstallServiceAccounts(ctx, install.ID); err != nil {
			return fmt.Errorf("unable to delete install service accounts: %w", err)
		}
		return tx.Delete(&app.Install{ID: install.ID}).Error
	}); err != nil {
		return fmt.Errorf("unable to forget install: %w", err)
	}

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
	return a.runnersHelpers.EnqueueOrgSignal(ctx, install.OrgID, sig)
}

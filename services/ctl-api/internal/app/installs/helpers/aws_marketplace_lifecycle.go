package helpers

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/awsmarketplace"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx/keys"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cronutil"
	emitterclient "github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/emitter/client"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/queuenames"
	queuesignal "github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/signal"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/request"
)

const (
	MarketplaceGraceSignalType          = "aws-marketplace-grace-expired"
	MarketplaceAgreementCheckSignalType = "aws-marketplace-agreement-check"

	marketplaceAgreementCheckEmitter  = app.AWSMarketplaceAgreementCheckEmitter
	marketplaceAgreementCheckSchedule = "0 * * * *"
)

// EndMarketplaceAgreement suspends an install whose agreement ended and schedules
// its deprovision for when the app's grace period is over. It is safe to repeat:
// an already suspended install keeps its first grace deadline.
func (h *Helpers) EndMarketplaceAgreement(ctx context.Context, install *app.Install, cfg *app.AppAWSMarketplaceConfig, agreementID, status string) (string, error) {
	result := "suspended"
	if MarketplaceAgreementEnded(install) {
		result = "already-suspended"
	} else if err := h.SuspendMarketplaceInstall(ctx, install, status); err != nil {
		return "", err
	}
	if err := h.scheduleMarketplaceGraceExpiry(ctx, install, agreementID, time.Now().Add(cfg.GracePeriodDuration())); err != nil {
		return "", err
	}
	return result, nil
}

func marketplaceGraceEmitterName(agreementID string) string {
	return "aws-marketplace-grace-" + agreementID
}

// scheduleMarketplaceGraceExpiry is idempotent while a grace timer is pending. A
// timer that already fired without starting a teardown means the expiry failed
// after its retries, so it fires again right away instead of waiting for a new
// grace period.
func (h *Helpers) scheduleMarketplaceGraceExpiry(ctx context.Context, install *app.Install, agreementID string, at time.Time) error {
	q, err := h.installSignalsQueue(ctx, install.ID)
	if err != nil {
		return err
	}
	name := marketplaceGraceEmitterName(agreementID)
	existing, err := h.findEmitter(ctx, q.ID, name)
	if err != nil {
		return err
	}
	if existing != nil {
		if !existing.Fired {
			return nil
		}
		wf, err := h.MarketplaceDeprovisionWorkflow(ctx, install, agreementID)
		if err != nil || wf != nil {
			return err
		}
		if err := h.removeEmitter(ctx, existing); err != nil {
			return err
		}
		at = time.Now()
	}
	if _, err := h.emitterClient.CreateEmitter(queueOwnerContext(ctx, q), &emitterclient.CreateEmitterRequest{
		QueueID:     q.ID,
		Name:        name,
		Description: "Deprovision after the AWS Marketplace agreement grace period",
		Mode:        app.QueueEmitterModeFireOnce,
		ScheduledAt: &at,
		SignalType:  MarketplaceGraceSignalType,
		SignalTemplate: queuesignal.NewRaw(MarketplaceGraceSignalType, map[string]any{
			"install_id":   install.ID,
			"agreement_id": agreementID,
		}),
	}); err != nil {
		return fmt.Errorf("unable to schedule grace period expiry: %w", err)
	}
	return nil
}

// ReactivateMarketplaceInstall undoes SuspendMarketplaceInstall when AWS reports
// the agreement live again. It drops the grace timer, so an agreement that ends
// later gets a full grace period.
func (h *Helpers) ReactivateMarketplaceInstall(ctx context.Context, install *app.Install, agreementID, status string) error {
	approval := app.InstallApprovalOptionApproveAll
	if saved := app.InstallApprovalOption(install.Labels[app.InstallLabelPreSuspendApproval]); saved == app.InstallApprovalOptionPrompt {
		approval = saved
	}
	if err := h.db.WithContext(ctx).
		Model(&app.InstallConfig{}).
		Where(app.InstallConfig{InstallID: install.ID}).
		Update("approval_option", approval).Error; err != nil {
		return fmt.Errorf("unable to set install approval option: %w", err)
	}
	install.Labels.RemoveKeys([]string{app.InstallLabelPreSuspendApproval})
	if err := h.SetMarketplaceAgreementStatus(ctx, install, status); err != nil {
		return err
	}
	return h.deleteInstallEmitter(ctx, install.ID, marketplaceGraceEmitterName(agreementID))
}

// DeleteMarketplaceAgreementCheck stops the hourly agreement check once the
// install is being torn down or forgotten.
func (h *Helpers) DeleteMarketplaceAgreementCheck(ctx context.Context, installID string) error {
	return h.deleteInstallEmitter(ctx, installID, marketplaceAgreementCheckEmitter)
}

// MarketplaceDeprovisionRequest is the idempotency key of the teardown an ended
// agreement starts.
func MarketplaceDeprovisionRequest(agreementID string) (string, string, error) {
	hash, err := request.Hash(map[string]string{"agreement_id": agreementID})
	if err != nil {
		return "", "", err
	}
	return "aws-marketplace-deprovision-" + agreementID, hash, nil
}

// MarketplaceDeprovisionWorkflow returns the teardown already started for the
// agreement, or nil when there is none.
func (h *Helpers) MarketplaceDeprovisionWorkflow(ctx context.Context, install *app.Install, agreementID string) (*app.Workflow, error) {
	requestID, _, err := MarketplaceDeprovisionRequest(agreementID)
	if err != nil {
		return nil, err
	}
	wf, err := h.lookupIdempotentWorkflow(ctx, install, IdempotentInstallWorkflowRequest{
		WorkflowType: app.WorkflowTypeDeprovision,
		RequestID:    requestID,
	})
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("unable to look up aws marketplace deprovision: %w", err)
	}
	return wf, nil
}

// stackDeleteHandoffKey marks a deprovision that one stack wait passed on to the next.
// It holds the request ID of the wait that took over, or is empty until one does.
const stackDeleteHandoffKey = "stack_delete_handoff"

func (h *Helpers) HandOffStackDeprovision(ctx context.Context, workflowID string) error {
	return h.setStackDeleteHandoff(ctx, workflowID, "")
}

func (h *Helpers) setStackDeleteHandoff(ctx context.Context, workflowID, requestID string) error {
	if err := h.db.WithContext(ctx).Model(&app.Workflow{}).
		Where(app.Workflow{ID: workflowID}).
		Update("metadata", gorm.Expr("coalesce(metadata, ''::hstore) || hstore(?, ?)", stackDeleteHandoffKey, requestID)).Error; err != nil {
		return fmt.Errorf("unable to record stack delete handoff: %w", err)
	}
	return nil
}

// ReusableStackDeprovision returns the deprovision a new stack delete request should
// report on: the running one, the last successful one when nothing has been deployed
// since, or a failed one the previous wait handed to this request.
func (h *Helpers) ReusableStackDeprovision(ctx context.Context, install *app.Install, requestID string) (*app.Workflow, error) {
	workflows := h.db.WithContext(ctx).
		Where(app.Workflow{OrgID: install.OrgID, OwnerType: "installs", OwnerID: install.ID}).
		Where("plan_only = ?", false).Session(&gorm.Session{})
	var last app.Workflow
	res := workflows.Where(app.Workflow{Type: app.WorkflowTypeDeprovision}).
		Order("created_at DESC").Limit(1).Find(&last)
	if res.Error != nil || res.RowsAffected == 0 {
		return nil, res.Error
	}
	taker, handedOff := workflowMetadataMap(&last)[stackDeleteHandoffKey]
	if handedOff && taker == "" {
		if err := h.setStackDeleteHandoff(ctx, last.ID, requestID); err != nil {
			return nil, err
		}
		taker = requestID
	}
	if last.FinishedAt.IsZero() {
		return &last, nil
	}
	if last.Status.Status != app.StatusSuccess {
		if handedOff && taker == requestID {
			return &last, nil
		}
		return nil, nil
	}
	var newer []app.Workflow
	if err := workflows.Select("type", "metadata").Where("created_at > ?", last.CreatedAt).Find(&newer).Error; err != nil {
		return nil, err
	}
	for i := range newer {
		if DeploysToInstall(newer[i].Type, workflowMetadataMap(&newer[i]), false) {
			return nil, nil
		}
	}
	return &last, nil
}

func (h *Helpers) deleteInstallEmitter(ctx context.Context, installID, name string) error {
	var q app.Queue
	err := h.db.WithContext(ctx).
		Where(app.Queue{OwnerID: installID, Name: queuenames.InstallSignalsQueueName}).
		First(&q).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("unable to find install signals queue: %w", err)
	}
	existing, err := h.findEmitter(ctx, q.ID, name)
	if err != nil || existing == nil {
		return err
	}
	return h.removeEmitter(ctx, existing)
}

func (h *Helpers) removeEmitter(ctx context.Context, em *app.QueueEmitter) error {
	if _, err := h.emitterClient.StopEmitter(ctx, em.ID); err != nil {
		return fmt.Errorf("unable to stop %s emitter: %w", em.Name, err)
	}
	if err := h.emitterClient.DeleteEmitter(ctx, em.ID); err != nil {
		return fmt.Errorf("unable to delete %s emitter: %w", em.Name, err)
	}
	return nil
}

// EnsureMarketplaceAgreementCheck schedules an hourly agreement check on the
// install, so an agreement that ended while its EventBridge event was lost still
// suspends the install and starts its grace period.
func (h *Helpers) EnsureMarketplaceAgreementCheck(ctx context.Context, installID string) error {
	q, err := h.installSignalsQueue(ctx, installID)
	if err != nil {
		return err
	}
	existing, err := h.findEmitter(ctx, q.ID, marketplaceAgreementCheckEmitter)
	if err != nil || existing != nil {
		return err
	}
	if _, err := h.emitterClient.CreateEmitter(queueOwnerContext(ctx, q), &emitterclient.CreateEmitterRequest{
		QueueID:         q.ID,
		Name:            marketplaceAgreementCheckEmitter,
		Description:     "Hourly AWS Marketplace agreement check",
		Mode:            app.QueueEmitterModeCron,
		CronSchedule:    marketplaceAgreementCheckSchedule,
		JitterWindow:    cronutil.MaxJitterWindow,
		SignalExpiresIn: time.Hour,
		SignalType:      MarketplaceAgreementCheckSignalType,
		SignalTemplate:  queuesignal.NewRaw(MarketplaceAgreementCheckSignalType, map[string]any{"install_id": installID}),
	}); err != nil {
		return fmt.Errorf("unable to create %s emitter: %w", marketplaceAgreementCheckEmitter, err)
	}
	return nil
}

func (h *Helpers) installSignalsQueue(ctx context.Context, installID string) (*app.Queue, error) {
	var q app.Queue
	if err := h.db.WithContext(ctx).
		Where(app.Queue{OwnerID: installID, Name: queuenames.InstallSignalsQueueName}).
		First(&q).Error; err != nil {
		return nil, fmt.Errorf("unable to find install signals queue: %w", err)
	}
	return &q, nil
}

// queueOwnerContext attributes emitters to the queue's creator and org when the
// caller is unauthenticated, such as the stack agreement check or a worker.
func queueOwnerContext(ctx context.Context, q *app.Queue) context.Context {
	if keys.CreatedByIDFromContext(ctx) == "" {
		ctx = cctx.SetAccountIDContext(ctx, q.CreatedByID)
	}
	if keys.OrgIDFromContext(ctx) == "" && q.OrgID != nil {
		ctx = cctx.SetOrgIDContext(ctx, *q.OrgID)
	}
	return ctx
}

func (h *Helpers) findEmitter(ctx context.Context, queueID, name string) (*app.QueueEmitter, error) {
	var existing app.QueueEmitter
	err := h.db.WithContext(ctx).
		Where(app.QueueEmitter{QueueID: queueID, Name: name}).
		First(&existing).Error
	if err == nil {
		return &existing, nil
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return nil, fmt.Errorf("unable to check %s emitter: %w", name, err)
}

func MarketplaceAgreementEnded(install *app.Install) bool {
	return awsmarketplace.IsEndedStatus(strings.TrimSpace(install.Labels[app.InstallLabelAgreementStatus]))
}

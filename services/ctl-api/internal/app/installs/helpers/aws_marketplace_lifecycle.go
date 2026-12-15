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
)

const (
	MarketplaceGraceSignalType          = "aws-marketplace-grace-expired"
	MarketplaceAgreementCheckSignalType = "aws-marketplace-agreement-check"

	marketplaceAgreementCheckEmitter  = "aws-marketplace-agreement-check"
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
	if err := h.scheduleMarketplaceGraceExpiry(ctx, install.ID, agreementID, time.Now().Add(cfg.GracePeriodDuration())); err != nil {
		return "", err
	}
	return result, nil
}

func (h *Helpers) scheduleMarketplaceGraceExpiry(ctx context.Context, installID, agreementID string, at time.Time) error {
	q, err := h.installSignalsQueue(ctx, installID)
	if err != nil {
		return err
	}
	name := "aws-marketplace-grace-" + agreementID
	exists, err := h.emitterExists(ctx, q.ID, name)
	if err != nil || exists {
		return err
	}
	if _, err := h.emitterClient.CreateEmitter(queueOwnerContext(ctx, q), &emitterclient.CreateEmitterRequest{
		QueueID:     q.ID,
		Name:        name,
		Description: "Deprovision after the AWS Marketplace agreement grace period",
		Mode:        app.QueueEmitterModeFireOnce,
		ScheduledAt: &at,
		SignalType:  MarketplaceGraceSignalType,
		SignalTemplate: queuesignal.NewRaw(MarketplaceGraceSignalType, map[string]any{
			"install_id":   installID,
			"agreement_id": agreementID,
		}),
	}); err != nil {
		return fmt.Errorf("unable to schedule grace period expiry: %w", err)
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
	exists, err := h.emitterExists(ctx, q.ID, marketplaceAgreementCheckEmitter)
	if err != nil || exists {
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

func (h *Helpers) emitterExists(ctx context.Context, queueID, name string) (bool, error) {
	var existing app.QueueEmitter
	err := h.db.WithContext(ctx).
		Where(app.QueueEmitter{QueueID: queueID, Name: name}).
		First(&existing).Error
	if err == nil {
		return true, nil
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, nil
	}
	return false, fmt.Errorf("unable to check %s emitter: %w", name, err)
}

func MarketplaceAgreementEnded(install *app.Install) bool {
	return awsmarketplace.IsEndedStatus(strings.TrimSpace(install.Labels[app.InstallLabelAgreementStatus]))
}

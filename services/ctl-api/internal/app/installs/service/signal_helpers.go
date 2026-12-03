package service

import (
	"context"
	"fmt"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/installs/helpers"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/installs/signals/appconfigupdated"
	forgetinstall "github.com/nuonco/nuon/services/ctl-api/internal/app/orgs/signals/forget_install"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
	dbgenerics "github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/generics"
	queueclient "github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/client"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/signal"
)

// getInstallQueueID returns the queue ID for the given install by queue name.
func (s *service) getInstallQueueID(ctx context.Context, installID, queueName string) (string, error) {
	var queue app.Queue
	if res := s.db.WithContext(ctx).Where("owner_id = ? AND name = ?", installID, queueName).First(&queue); res.Error != nil {
		return "", fmt.Errorf("unable to get install queue %s: %w", queueName, res.Error)
	}
	return queue.ID, nil
}

// getInstallWorkflowsQueueID returns the install-workflows queue ID.
func (s *service) getInstallWorkflowsQueueID(ctx context.Context, installID string) (string, error) {
	return s.getInstallQueueID(ctx, installID, helpers.InstallWorkflowsQueueName)
}

// getInstallSignalsQueueID returns the install-signals queue ID.
func (s *service) getInstallSignalsQueueID(ctx context.Context, installID string) (string, error) {
	return s.getInstallQueueID(ctx, installID, helpers.InstallSignalsQueueName)
}

// getInstallStateManagerQueueID returns the state-manager queue ID.
func (s *service) getInstallStateManagerQueueID(ctx context.Context, installID string) (string, error) {
	return s.getInstallQueueID(ctx, installID, helpers.InstallStateManagerQueueName)
}

// enqueueInstallSignal enqueues a v2 signal to the given install queue.
func (s *service) enqueueInstallSignal(ctx context.Context, queueID string, sig signal.Signal, ownerID, ownerType string) error {
	_, err := s.queueClient.EnqueueSignal(cctx.Snapshot(ctx), &queueclient.EnqueueSignalRequest{
		QueueID:   queueID,
		Signal:    sig,
		OwnerID:   ownerID,
		OwnerType: ownerType,
	})
	return err
}

func (s *service) enqueueOrgForgetInstallSignal(ctx context.Context, orgID, installID string) error {
	ctx = cctx.Snapshot(ctx)
	sig := &forgetinstall.Signal{
		OrgID:     orgID,
		InstallID: installID,
	}

	err := s.runnersHelpers.EnqueueOrgSignal(ctx, orgID, sig)
	if err == nil || !dbgenerics.IsGormErrRecordNotFound(err) {
		return err
	}

	// org-signals queue may not exist for legacy orgs
	if err := s.orgsHelpers.EnsureOrgQueue(ctx, orgID); err != nil {
		return err
	}
	return s.runnersHelpers.EnqueueOrgSignal(ctx, orgID, sig)
}

func (s *service) reconcileInstallEmitters(ctx context.Context, installID string) error {
	queueID, err := s.getInstallSignalsQueueID(ctx, installID)
	if err != nil {
		return err
	}
	if err := s.enqueueInstallSignal(ctx, queueID, &appconfigupdated.Signal{InstallID: installID}, "", ""); err != nil {
		return fmt.Errorf("enqueue reconcile-emitters signal: %w", err)
	}
	return nil
}

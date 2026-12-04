package syncer

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/cockroachdb/errors"
	"github.com/lib/pq"
	"go.uber.org/zap"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/pkg/config"
	configsync "github.com/nuonco/nuon/pkg/config/sync"
	"github.com/nuonco/nuon/pkg/urlpolicy"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	actionshelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/actions/helpers"
	appshelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/apps/helpers"
	componenthelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/components/helpers"
	createdsignal "github.com/nuonco/nuon/services/ctl-api/internal/app/components/signals/created"
	installhelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/installs/helpers"
	runbookshelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/runbooks/helpers"
	vcshelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/vcs/helpers"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/config/syncer/triggers"
	queueclient "github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/client"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/signal"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/terraform"
)

// RunDeps carries everything the syncer needs to run against the database.
type RunDeps struct {
	DB               *gorm.DB
	AppsHelpers      *appshelpers.Helpers
	ComponentHelpers *componenthelpers.Helpers
	ActionsHelpers   *actionshelpers.Helpers
	RunbooksHelpers  *runbookshelpers.Helpers
	InstallHelpers   *installhelpers.Helpers
	VCSHelpers       *vcshelpers.Helpers
	TFClient         terraform.Client
	Metrics          *Metrics
	Logger           *zap.Logger
	URLPolicy        *urlpolicy.Policy
}

type RunRequest struct {
	AppID       string
	AppConfigID string

	// DispatchBuilds: see components.SyncComponentParams.DispatchBuilds.
	DispatchBuilds bool

	// SyncBranches opts in to writing app branches from the config; see WithBranchSync.
	SyncBranches bool

	// Deprecated: branches are not synced unless SyncBranches is set. When both
	// are set, SkipBranches wins.
	SkipBranches bool
}

type RunResult struct {
	AppConfigID         string
	ComponentIDs        []string
	ActionIDs           []string
	RunbookIDs          []string
	ComponentsScheduled []configsync.ComponentState

	// Caller must provision these queues after Run returns; the sync is transactional.
	ComponentsCreated []string

	// Caller must provision these queues after Run returns; the sync is transactional.
	AppBranchesCreated []string

	AppBranchConfigsUpdated []configsync.AppBranchConfigState
}

// Run syncs an app config from its stored intermediate config, driving the
// status through syncing to active or error. The single path from intermediate
// config to database records — the branch run and POST /configs/:id/sync both
// go through it.
func Run(ctx context.Context, deps RunDeps, req RunRequest) (res *RunResult, retErr error) {
	started := time.Now()
	stage := "load"
	committed := false
	defer func() {
		if res == nil && retErr == nil {
			return
		}
		outcome := deps.Metrics.recordForApp(ctx, started, req.AppID, stage, retErr)
		if retErr != nil && deps.Logger != nil {
			cctx.GetLogger(ctx, deps.Logger).Warn("config sync failed",
				zap.String("app_id", req.AppID), zap.String("app_config_id", req.AppConfigID),
				zap.String("outcome", outcome), zap.String("stage", stage),
				zap.Bool("config_committed", committed), zap.Error(retErr))
		}
	}()

	var appConfig app.AppConfig
	if res := deps.DB.WithContext(ctx).Where(app.AppConfig{ID: req.AppConfigID, AppID: req.AppID}).First(&appConfig); res.Error != nil {
		return nil, fmt.Errorf("unable to load app config: %w", res.Error)
	}

	setStatus(ctx, deps.DB, &appConfig, app.AppConfigStatusSyncing, "syncing config")

	stage = "intermediate"
	intermediateJSON, err := appConfig.IntermediateConfig.Get(ctx)
	if err != nil {
		return nil, markSyncFailed(ctx, deps.DB, &appConfig, fmt.Errorf("unable to get intermediate config: %w", err))
	}

	stage = "decode"
	var cfg config.AppConfig
	decoder := json.NewDecoder(strings.NewReader(intermediateJSON))
	decoder.UseNumber()
	if err := decoder.Decode(&cfg); err != nil {
		return nil, markSyncFailed(ctx, deps.DB, &appConfig, fmt.Errorf("unable to unmarshal intermediate config: %w", err))
	}

	opts := []Option{WithURLPolicy(deps.URLPolicy)}
	if req.DispatchBuilds {
		opts = append(opts, WithComponentBuildDispatch())
	}
	if req.SyncBranches && !req.SkipBranches {
		opts = append(opts, WithBranchSync())
	}

	var result RunResult
	stage = "sync_transaction"
	err = deps.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		s := NewDBSyncer(
			tx,
			deps.AppsHelpers,
			deps.ComponentHelpers,
			deps.ActionsHelpers,
			deps.RunbooksHelpers,
			deps.InstallHelpers,
			deps.VCSHelpers,
			deps.TFClient,
			req.AppID,
			&cfg,
			req.AppConfigID,
			opts...,
		)
		if err := s.Sync(ctx); err != nil {
			return err
		}
		activeStatus := app.NewCompositeStatus(ctx, app.Status(app.AppConfigStatusActive))
		activeStatus.StatusHumanDescription = "synced successfully"
		if err := triggers.Sync(
			ctx, tx, &cfg, appConfig.OrgID, appConfig.AppID, appConfig.ID,
		); err != nil {
			return fmt.Errorf("unable to sync triggers: %w", err)
		}

		if err = tx.Model(&appConfig).Updates(map[string]any{
			"status":             app.AppConfigStatusActive,
			"status_description": "synced successfully",
			"status_v2":          activeStatus,
			"component_ids":      pq.StringArray(s.GetComponentStateIds()),
			"action_ids":         pq.StringArray(s.GetActionStateIds()),
			"runbook_ids":        pq.StringArray(s.GetRunbookStateIds()),
		}).Error; err != nil {
			return errors.Wrap(err, "unable to activate app config")
		}

		result = RunResult{
			AppConfigID:             s.GetAppConfigID(),
			ComponentIDs:            s.GetComponentStateIds(),
			ActionIDs:               s.GetActionStateIds(),
			RunbookIDs:              s.GetRunbookStateIds(),
			ComponentsScheduled:     s.GetComponentsScheduled(),
			ComponentsCreated:       s.GetComponentsCreated(),
			AppBranchesCreated:      s.GetAppBranchesCreated(),
			AppBranchConfigsUpdated: s.GetAppBranchConfigsUpdated(),
		}

		return nil
	})
	if err != nil {
		return nil, markSyncFailed(ctx, deps.DB, &appConfig, err)
	}

	committed = true
	stage = "deferred_queues"
	if err := provisionDeferredQueues(ctx, deps, &result); err != nil {
		return nil, markSyncFailed(ctx, deps.DB, &appConfig, err)
	}

	return &result, nil
}

// Queue creation starts Temporal workflows, so the sync transaction defers it to
// here. It lives in Run rather than in each caller so no caller can skip it.
func provisionDeferredQueues(ctx context.Context, deps RunDeps, result *RunResult) error {
	queueClient := deps.ComponentHelpers.QueueClient()

	for _, componentID := range result.ComponentsCreated {
		if _, err := deps.ComponentHelpers.EnsureComponentQueues(ctx, componentID); err != nil {
			return fmt.Errorf("unable to create queues for component %s: %w", componentID, err)
		}

		q, err := queueClient.GetDefaultQueueByOwner(ctx, componentID, "components")
		if err != nil {
			return fmt.Errorf("unable to get queue for component %s: %w", componentID, err)
		}

		dedupeKey := fmt.Sprintf("component-created:%s", componentID)
		if _, err := queueClient.EnqueueSignal(ctx, &queueclient.EnqueueSignalRequest{
			QueueID:   q.ID,
			OwnerID:   componentID,
			OwnerType: "components",
			DedupeKey: &dedupeKey,
			Signal: &createdsignal.Signal{
				ComponentID: componentID,
			},
		}); err != nil {
			return fmt.Errorf("unable to enqueue created signal for component %s: %w", componentID, err)
		}
	}

	for _, branchID := range result.AppBranchesCreated {
		if err := deps.AppsHelpers.EnsureAppBranchQueues(ctx, branchID); err != nil {
			return fmt.Errorf("unable to create queues for app branch %s: %w", branchID, err)
		}
	}

	for _, branchConfig := range result.AppBranchConfigsUpdated {
		if err := deps.AppsHelpers.EnqueueAppBranchConfigSignals(ctx, branchConfig.AppBranchID, branchConfig.AppBranchConfigID); err != nil {
			return fmt.Errorf("unable to enqueue app branch config signals for %s: %w", branchConfig.AppBranchID, err)
		}
	}

	return nil
}

func setStatus(ctx context.Context, db *gorm.DB, appConfig *app.AppConfig, status app.AppConfigStatus, description string) {
	statusV2 := app.NewCompositeStatus(ctx, app.Status(status))
	statusV2.StatusHumanDescription = description
	db.WithContext(ctx).Model(appConfig).Updates(map[string]any{
		"status":             status,
		"status_description": description,
		"status_v2":          statusV2,
	})
}

// markSyncFailed records the failure on the config and returns err unchanged.
func markSyncFailed(ctx context.Context, db *gorm.DB, appConfig *app.AppConfig, err error) error {
	setStatus(ctx, db, appConfig, app.AppConfigStatusError, fmt.Sprintf("sync failed: %s", signal.HumanError(err)))
	return err
}

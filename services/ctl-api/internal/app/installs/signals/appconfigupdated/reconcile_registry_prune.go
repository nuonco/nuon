package appconfigupdated

import (
	"fmt"
	"time"

	"go.temporal.io/sdk/log"
	"go.temporal.io/sdk/workflow"

	"github.com/nuonco/nuon/pkg/config"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/installs/signals/registryprune"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/installs/worker/activities"
	emitterclient "github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/emitter/client"
)

const registryPruneSchedule = "0 9 * * *"

func (s *Signal) reconcileRegistryPruneEmitter(
	ctx workflow.Context,
	l log.Logger,
	install *app.Install,
) error {
	retention, err := activities.AwaitGetRegistryRetentionMode(ctx, &activities.GetRegistryRetentionModeRequest{
		InstallID: install.ID,
	})
	if err != nil {
		return fmt.Errorf("unable to get registry retention mode: %w", err)
	}

	if retention.Mode == config.RegistryRetentionModeOff {
		found, err := activities.AwaitGetInstallRegistryPruneQueue(ctx, &activities.GetInstallRegistryPruneQueueRequest{
			InstallID: install.ID,
		})
		if err != nil {
			return fmt.Errorf("unable to get registry prune queue: %w", err)
		}
		if found.Queue == nil {
			return nil
		}
		existing, err := emitterclient.AwaitGetEmittersByQueueID(ctx, found.Queue.ID)
		if err != nil {
			return fmt.Errorf("unable to get registry prune queue emitters: %w", err)
		}
		stopAndDeleteEmitters(ctx, l, existing)
		return nil
	}

	queue, err := activities.AwaitEnsureInstallRegistryPruneQueue(ctx, &activities.EnsureInstallRegistryPruneQueueRequest{
		InstallID: install.ID,
	})
	if err != nil {
		return fmt.Errorf("unable to ensure registry prune queue: %w", err)
	}
	existing, err := emitterclient.AwaitGetEmittersByQueueID(ctx, queue.ID)
	if err != nil {
		return fmt.Errorf("unable to get registry prune queue emitters: %w", err)
	}

	name := registryPruneEmitterPrefix + install.ID
	if len(existing) == 1 && existing[0].Name == name && existing[0].CronSchedule == registryPruneSchedule {
		return nil
	}
	stopAndDeleteEmitters(ctx, l, existing)

	if _, err := emitterclient.AwaitCreateEmitter(ctx, &emitterclient.CreateEmitterRequest{
		QueueID:         queue.ID,
		Name:            name,
		Description:     fmt.Sprintf("registry prune for install %s", install.ID),
		Mode:            app.QueueEmitterModeCron,
		CronSchedule:    registryPruneSchedule,
		SignalExpiresIn: 15 * time.Minute,
		JitterWindow:    driftJitterWindow,
		SignalType:      registryprune.SignalType,
		SignalTemplate:  &registryprune.Signal{InstallID: install.ID},
	}); err != nil {
		return fmt.Errorf("unable to create registry prune emitter %s: %w", name, err)
	}
	return nil
}

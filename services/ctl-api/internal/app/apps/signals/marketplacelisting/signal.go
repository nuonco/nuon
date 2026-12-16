package marketplacelisting

import (
	"fmt"
	"time"

	"go.temporal.io/sdk/workflow"

	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/awsmarketplace/listings"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/signal"
)

const SignalType signal.SignalType = "aws-marketplace-listing-reconcile"

const (
	pollInterval = 30 * time.Second
	busyInterval = time.Minute
	// AWS scans a Quick Launch template for about 15 minutes; two hours
	// covers a slow scan without holding a queue slot indefinitely.
	maxPolls = 240
	maxBusy  = 10

	autoPublishTemplatesChangeID = "aws-marketplace-auto-publish-templates"
)

// Signal brings the app's AWS Marketplace listing in line with its
// aws_marketplace.listing config, one change set at a time, then publishes
// the Quick Launch template when the config sets auto_publish_templates.
type Signal struct {
	AppID string `json:"app_id" validate:"required"`

	// ChangeSetID is a change set this signal was started to wait on.
	ChangeSetID string `json:"change_set_id,omitempty"`
}

var (
	_ signal.Signal                     = (*Signal)(nil)
	_ signal.SignalWithLifecycleContext = (*Signal)(nil)
)

func (s *Signal) Type() signal.SignalType { return SignalType }

func (s *Signal) LifecycleContext() signal.SignalLifecycleContext {
	return signal.SignalLifecycleContext{
		Operation: string(SignalType),
		OwnerID:   s.AppID,
		OwnerType: "apps",
		Metadata: map[string]any{
			"change_set_id": s.ChangeSetID,
		},
	}
}

func (s *Signal) Validate(_ workflow.Context) error {
	if s.AppID == "" {
		return fmt.Errorf("app_id is required")
	}
	return nil
}

func (s *Signal) Execute(ctx workflow.Context) error {
	err := awaitDone(ctx, s.ChangeSetID, func(owned string) (*listings.ReconcileResult, error) {
		res, err := AwaitReconcileListing(ctx, ReconcileListingRequest{
			Req: &ReconcileListingInput{AppID: s.AppID, ChangeSetID: owned},
		})
		if err != nil {
			return nil, fmt.Errorf("unable to reconcile aws marketplace listing: %w", err)
		}
		return res, nil
	})
	if err != nil {
		return err
	}
	if workflow.GetVersion(ctx, autoPublishTemplatesChangeID, workflow.DefaultVersion, 1) == workflow.DefaultVersion {
		return nil
	}
	return awaitDone(ctx, "", func(owned string) (*listings.ReconcileResult, error) {
		res, err := AwaitAutoPublishTemplates(ctx, AutoPublishTemplatesRequest{
			Req: &AutoPublishTemplatesInput{AppID: s.AppID, ChangeSetID: owned},
		})
		if err != nil {
			return nil, fmt.Errorf("unable to auto publish aws marketplace template: %w", err)
		}
		return res, nil
	})
}

// awaitDone runs step until it reports done, sleeping while a change set it
// depends on is running or the product is busy with another one.
func awaitDone(ctx workflow.Context, owned string, step func(owned string) (*listings.ReconcileResult, error)) error {
	busy := 0
	for range maxPolls {
		res, err := step(owned)
		if err != nil {
			return err
		}
		switch res.Next {
		case listings.NextDone:
			return nil
		case listings.NextBusy:
			busy++
			if busy > maxBusy {
				return fmt.Errorf("the aws marketplace product stayed busy with another change set")
			}
			if err := workflow.Sleep(ctx, busyInterval); err != nil {
				return err
			}
		default:
			owned = res.ChangeSetID
			if err := workflow.Sleep(ctx, pollInterval); err != nil {
				return err
			}
		}
	}
	return fmt.Errorf("aws marketplace change set %s did not finish within %s", owned, maxPolls*pollInterval)
}

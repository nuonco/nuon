package awsmarketplacegrace

import (
	"fmt"
	"time"

	"go.temporal.io/sdk/workflow"
	"go.uber.org/zap"

	"github.com/nuonco/nuon/services/ctl-api/internal/app/installs/worker/activities"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/log"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/signal"
)

const SignalType signal.SignalType = "aws-marketplace-grace-expired"

// GracePeriod is how long an install keeps running after its AWS Marketplace
// agreement ends, so a buyer who cancels by mistake can resubscribe.
const GracePeriod = 7 * 24 * time.Hour

type Signal struct {
	InstallID   string `json:"install_id"`
	AgreementID string `json:"agreement_id"`
}

var (
	_ signal.Signal                     = (*Signal)(nil)
	_ signal.SignalWithLifecycleContext = (*Signal)(nil)
)

func (s *Signal) Type() signal.SignalType { return SignalType }

func (s *Signal) LifecycleContext() signal.SignalLifecycleContext {
	return signal.SignalLifecycleContext{
		InstallID: &s.InstallID,
		Operation: string(SignalType),
	}
}

func (s *Signal) Validate(ctx workflow.Context) error {
	if s.InstallID == "" || s.AgreementID == "" {
		return fmt.Errorf("install_id and agreement_id are required")
	}
	return nil
}

func (s *Signal) Execute(ctx workflow.Context) error {
	l, err := log.WorkflowLogger(ctx)
	if err != nil {
		return fmt.Errorf("unable to create logger: %w", err)
	}
	resp, err := activities.AwaitExpireAWSMarketplaceAgreement(ctx, activities.ExpireAWSMarketplaceAgreementRequest{
		InstallID:   s.InstallID,
		AgreementID: s.AgreementID,
	})
	if err != nil {
		return fmt.Errorf("expire aws marketplace agreement: %w", err)
	}
	l.Info("aws marketplace grace period ended",
		zap.String("install_id", s.InstallID),
		zap.String("agreement_id", s.AgreementID),
		zap.String("agreement_status", resp.Status),
		zap.String("action", string(resp.Action)),
		zap.String("workflow_id", resp.WorkflowID))
	return nil
}

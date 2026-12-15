package awsmarketplaceagreementcheck

import (
	"fmt"

	"go.temporal.io/sdk/workflow"
	"go.uber.org/zap"

	"github.com/nuonco/nuon/services/ctl-api/internal/app/installs/helpers"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/installs/worker/activities"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/log"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/signal"
)

const SignalType signal.SignalType = helpers.MarketplaceAgreementCheckSignalType

type Signal struct {
	InstallID string `json:"install_id"`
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
	if s.InstallID == "" {
		return fmt.Errorf("install_id is required")
	}
	return nil
}

func (s *Signal) Execute(ctx workflow.Context) error {
	l, err := log.WorkflowLogger(ctx)
	if err != nil {
		return fmt.Errorf("unable to create logger: %w", err)
	}
	resp, err := activities.AwaitCheckAWSMarketplaceAgreement(ctx, activities.CheckAWSMarketplaceAgreementRequest{
		InstallID: s.InstallID,
	})
	if err != nil {
		return fmt.Errorf("check aws marketplace agreement: %w", err)
	}
	l.Info("aws marketplace agreement checked",
		zap.String("install_id", s.InstallID),
		zap.String("agreement_status", resp.Status),
		zap.String("result", resp.Result))
	return nil
}

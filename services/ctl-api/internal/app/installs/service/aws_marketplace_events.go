package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	cloudconnections "github.com/nuonco/nuon/services/ctl-api/internal/app/cloud-connections"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/installs/signals/awsmarketplacegrace"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/awsmarketplace"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
	emitterclient "github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/emitter/client"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/queuenames"
)

const (
	maxMarketplaceEventBytes = 256 << 10
	pendingParameterLifetime = 10 * time.Second
)

type AWSMarketplaceEventResult struct {
	Result string `json:"result"`
}

// HandleAWSMarketplaceEvent receives seller agreement events from the
// EventBridge API destination created by the aws-marketplace-seller cloud
// connection. The event body only says which agreement changed; its state is
// always read back from the Agreement API.
func (s *service) HandleAWSMarketplaceEvent(ctx *gin.Context) {
	connectionID := ctx.Param("connection_id")
	token := ctx.GetHeader(cloudconnections.MarketplaceEventsTokenHeader)
	if !cloudconnections.VerifyMarketplaceEventsToken(s.cloudConnectionIssuer, connectionID, token) {
		ctx.JSON(http.StatusUnauthorized, stderr.ErrResponse{Error: "unauthorized", Description: "invalid marketplace events token"})
		return
	}

	var connection app.CloudConnection
	if err := s.db.WithContext(ctx).Where(app.CloudConnection{ID: connectionID}).First(&connection).Error; err != nil {
		ctx.JSON(http.StatusNotFound, stderr.ErrResponse{Error: "not found", Description: "cloud connection not found"})
		return
	}
	if connection.Preset != app.CloudConnectionPresetAWSMarketplaceSeller {
		ctx.JSON(http.StatusBadRequest, stderr.ErrResponse{Error: "invalid connection", Description: "cloud connection is not an aws-marketplace-seller connection"})
		return
	}

	body, err := io.ReadAll(io.LimitReader(ctx.Request.Body, maxMarketplaceEventBytes))
	if err != nil {
		ctx.Error(stderr.NewInvalidRequest(err))
		return
	}
	event, err := awsmarketplace.ParseAgreementEvent(body)
	if err != nil {
		s.l.Info("ignoring aws marketplace event", zap.String("connection_id", connectionID), zap.Error(err))
		ctx.JSON(http.StatusAccepted, AWSMarketplaceEventResult{Result: "ignored"})
		return
	}

	cctx.SetOrgIDGinContext(ctx, connection.OrgID)
	cctx.SetAccountIDGinContext(ctx, connection.CreatedByID)

	l := s.l.With(
		zap.String("connection_id", connectionID),
		zap.String("event_id", event.ID),
		zap.String("event_type", event.DetailType),
		zap.String("agreement_id", event.Detail.Agreement.ID))

	var result string
	switch event.DetailType {
	case awsmarketplace.EventTypeAgreementCreated:
		result, err = s.handleMarketplaceAgreementCreated(ctx, &connection, event)
	case awsmarketplace.EventTypeAgreementEnded:
		result, err = s.handleMarketplaceAgreementEnded(ctx, &connection, event)
	}
	if err != nil {
		l.Error("aws marketplace event failed", zap.Error(err))
		ctx.Error(err)
		return
	}
	l.Info("aws marketplace event handled", zap.String("result", result))
	ctx.JSON(http.StatusAccepted, AWSMarketplaceEventResult{Result: result})
}

func (s *service) marketplaceConfigForAgreement(ctx context.Context, connection *app.CloudConnection, agreement *awsmarketplace.Agreement) (*app.AppAWSMarketplaceConfig, error) {
	var appIDs []string
	if err := s.db.WithContext(ctx).
		Model(&app.AppAWSMarketplaceConfig{}).
		Where(app.AppAWSMarketplaceConfig{OrgID: connection.OrgID, SellerCloudConnectionID: connection.ID}).
		Distinct("app_id").
		Pluck("app_id", &appIDs).Error; err != nil {
		return nil, err
	}
	for _, appID := range appIDs {
		cfg, err := s.helpers.LatestMarketplaceConfig(ctx, appID)
		if err != nil || cfg.SellerCloudConnectionID != connection.ID {
			continue
		}
		if slices.Contains(agreement.ResourceIDs, cfg.SaaSProductID) {
			return cfg, nil
		}
	}
	return nil, nil
}

// handleMarketplaceAgreementCreated clears a stale launch secret left by an
// earlier agreement, so a resubscribing buyer cannot launch against an install
// that was already torn down. Marketplace keeps one secret per buyer and
// product, so it is left alone while another agreement is still live.
func (s *service) handleMarketplaceAgreementCreated(ctx *gin.Context, connection *app.CloudConnection, event *awsmarketplace.AgreementEvent) (string, error) {
	if event.Detail.Agreement.Intent != awsmarketplace.AgreementIntentNew {
		return "ignored-intent", nil
	}
	seller, err := s.helpers.MarketplaceSeller(ctx, connection.OrgID, connection.ID)
	if err != nil {
		return "", err
	}
	agreement, err := seller.DescribeAgreement(ctx, event.Detail.Agreement.ID)
	if err != nil {
		return "", err
	}
	cfg, err := s.marketplaceConfigForAgreement(ctx, connection, agreement)
	if err != nil {
		return "", err
	}
	if cfg == nil {
		return "ignored-product", nil
	}
	active, err := seller.ActiveAgreementIDs(ctx, cfg.SaaSProductID, agreement.AcceptorAccountID)
	if err != nil {
		return "", err
	}
	for _, id := range active {
		if id != agreement.ID {
			return "kept-live-agreement", nil
		}
	}
	err = seller.PutDeploymentParameter(ctx, cfg.SaaSProductID, agreement.ID, awsmarketplace.PendingDeploymentParameter, time.Now().Add(pendingParameterLifetime))
	if errors.Is(err, awsmarketplace.ErrSetupIncomplete) {
		return "no-setup", nil
	}
	if err != nil {
		return "", err
	}
	return "reset-pending", nil
}

func (s *service) handleMarketplaceAgreementEnded(ctx *gin.Context, connection *app.CloudConnection, event *awsmarketplace.AgreementEvent) (string, error) {
	seller, err := s.helpers.MarketplaceSeller(ctx, connection.OrgID, connection.ID)
	if err != nil {
		return "", err
	}
	agreement, err := seller.DescribeAgreement(ctx, event.Detail.Agreement.ID)
	if err != nil {
		return "", err
	}
	if !awsmarketplace.IsEndedStatus(agreement.Status) {
		return "ignored-status", nil
	}
	install, err := s.helpers.MarketplaceInstallByAgreement(ctx, connection.OrgID, agreement.ID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "no-install", nil
	}
	if err != nil {
		return "", err
	}
	result := "suspended"
	if awsmarketplace.IsEndedStatus(strings.ToUpper(install.Labels[app.InstallLabelAgreementStatus])) {
		result = "already-suspended"
	} else if err := s.helpers.SuspendMarketplaceInstall(ctx, install, agreement.Status); err != nil {
		return "", err
	}
	if err := s.scheduleMarketplaceGraceExpiry(ctx, install.ID, agreement.ID, time.Now().Add(awsmarketplacegrace.GracePeriod)); err != nil {
		return "", err
	}
	return result, nil
}

func (s *service) scheduleMarketplaceGraceExpiry(ctx context.Context, installID, agreementID string, at time.Time) error {
	var q app.Queue
	if err := s.db.WithContext(ctx).
		Where(app.Queue{OwnerID: installID, Name: queuenames.InstallSignalsQueueName}).
		First(&q).Error; err != nil {
		return fmt.Errorf("unable to find install signals queue: %w", err)
	}
	_, err := s.emitterClient.CreateEmitter(ctx, &emitterclient.CreateEmitterRequest{
		QueueID:     q.ID,
		Name:        "aws-marketplace-grace-" + agreementID,
		Description: "Deprovision after the AWS Marketplace agreement grace period",
		Mode:        app.QueueEmitterModeFireOnce,
		ScheduledAt: &at,
		SignalType:  awsmarketplacegrace.SignalType,
		SignalTemplate: &awsmarketplacegrace.Signal{
			InstallID:   installID,
			AgreementID: agreementID,
		},
	})
	if err != nil {
		return fmt.Errorf("unable to schedule grace period expiry: %w", err)
	}
	return nil
}

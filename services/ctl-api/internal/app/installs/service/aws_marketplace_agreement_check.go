package service

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/plugins"
)

type CheckAWSMarketplaceAgreementRequest struct {
	InstallID   string `json:"install_id"`
	AgreementID string `json:"agreement_id"`
}

type AWSMarketplaceAgreementCheck struct {
	Active bool   `json:"active"`
	Status string `json:"status"`
}

// CheckAWSMarketplaceAgreement is called by the Quick Launch stack's setup
// guard with the phone home token from the deployment parameter secret.
func (s *service) CheckAWSMarketplaceAgreement(ctx *gin.Context) {
	var req CheckAWSMarketplaceAgreementRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		ctx.Error(stderr.NewInvalidRequest(err))
		return
	}
	unknown := AWSMarketplaceAgreementCheck{Status: "unknown"}

	token := bearerToken(ctx.GetHeader("Authorization"))
	if req.InstallID == "" || token == "" || !s.validInstallPhoneHomeToken(ctx, req.InstallID, token) {
		ctx.JSON(http.StatusUnauthorized, stderr.ErrResponse{Error: "unauthorized", Description: "a valid install phone home token is required"})
		return
	}

	var install app.Install
	if err := s.db.WithContext(ctx).Where(app.Install{ID: req.InstallID}).First(&install).Error; err != nil {
		ctx.Error(err)
		return
	}
	agreementID := install.Labels[app.InstallLabelAgreementID]
	if agreementID == "" || (req.AgreementID != "" && req.AgreementID != agreementID) {
		ctx.JSON(http.StatusOK, unknown)
		return
	}

	cfg, err := s.helpers.LatestMarketplaceConfig(ctx, install.AppID)
	if err != nil {
		ctx.Error(err)
		return
	}
	seller, err := s.helpers.MarketplaceSeller(ctx, cfg.OrgID, cfg.SellerCloudConnectionID)
	if err != nil {
		ctx.Error(err)
		return
	}
	agreement, err := seller.DescribeAgreement(ctx, agreementID)
	if err != nil {
		ctx.Error(err)
		return
	}
	if agreement.AcceptorAccountID != install.Labels[app.InstallLabelBuyerAccountID] {
		ctx.JSON(http.StatusOK, unknown)
		return
	}
	if err := s.helpers.EnsureMarketplaceAgreementCheck(ctx, install.ID); err != nil {
		s.l.Warn("unable to schedule aws marketplace agreement check", zap.String("install_id", install.ID), zap.Error(err))
	}
	s.l.Info("aws marketplace agreement check",
		zap.String("install_id", install.ID),
		zap.String("agreement_id", agreementID),
		zap.String("status", agreement.Status))
	ctx.JSON(http.StatusOK, AWSMarketplaceAgreementCheck{
		Active: agreement.Active(),
		Status: strings.ToLower(agreement.Status),
	})
}

func (s *service) validInstallPhoneHomeToken(ctx context.Context, installID, token string) bool {
	versions := plugins.TableName(s.db, app.InstallStackVersion{})
	tokens := plugins.TableName(s.db, app.Token{})
	var count int64
	err := s.db.WithContext(ctx).
		Model(&app.InstallStackVersion{}).
		Joins("JOIN "+tokens+" ON "+tokens+".id = "+versions+".phone_home_token_id AND "+tokens+".deleted_at = 0").
		Where(versions+".install_id = ? AND "+versions+".deleted_at = 0", installID).
		Where(versions+".phone_home_token_revoked_at IS NULL").
		Where(versions+".status->>'status' <> ?", app.InstallStackVersionStatusExpired).
		Where(tokens+".token = ? AND "+tokens+".expires_at > ?", token, time.Now()).
		Count(&count).Error
	return err == nil && count > 0
}

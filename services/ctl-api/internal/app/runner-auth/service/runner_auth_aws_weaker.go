package service

import (
	"errors"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
)

func (s *service) refuseWeakerAWSAuth(ctx *gin.Context, metricTags map[string]string, runner *app.Runner) bool {
	method := runner.RunnerGroup.Settings.AWSAuthMethod
	if method != app.RunnerAWSAuthMethodSTSBound && method != app.RunnerAWSAuthMethodSTSVendor {
		return false
	}

	enabled, err := s.features.OrgHasFeature(ctx.Request.Context(), runner.OrgID, app.OrgFeatureRunnerRefuseWeakerAuth)
	if err != nil {
		metricTags["reason"] = "feature_lookup_error"
		s.l.Error("runner auth: failed to check org features", zap.String("runner_id", runner.ID), zap.Error(err))
		ctx.Error(stderr.ErrSystem{
			Err:         errors.New("internal error"),
			Description: "failed to verify runner",
		})
		ctx.Abort()
		return true
	}
	if !enabled {
		return false
	}

	metricTags["reason"] = "weaker_method_refused"
	s.l.Warn("runner auth: refused weaker auth method",
		zap.String("runner_id", runner.ID),
		zap.String("org_id", runner.OrgID),
		zap.String("attempted", metricTags["auth_method"]),
		zap.String("aws_auth_method", string(method)))
	ctx.Error(stderr.ErrAuthentication{
		Err:         errors.New("authentication failed"),
		Description: "authentication failed",
	})
	ctx.Abort()
	return true
}

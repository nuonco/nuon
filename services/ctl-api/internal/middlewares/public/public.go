package public

import (
	"fmt"

	"github.com/gin-gonic/gin"
	"go.uber.org/fx"
	"go.uber.org/zap"

	"github.com/nuonco/nuon/services/ctl-api/internal"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
)

var publicEndpointList map[[2]string]struct{} = map[[2]string]struct{}{
	{"GET", "/livez"}:                            {},
	{"GET", "/version"}:                          {},
	{"GET", "/readyz"}:                           {},
	{"OPTIONS", "*"}:                             {},
	{"GET", "/docs/*any"}:                        {},
	{"GET", "/oapi/v2"}:                          {},
	{"GET", "/oapi/v3"}:                          {},
	{"GET", "/.well-known/jwks.json"}:            {},
	{"GET", "/.well-known/openid-configuration"}: {},
	{"GET", "/v1/general/config-schema"}:         {},
	{"GET", "/v1/general/config-schema/:type"}:   {},

	{"*", "/httpbin/*any"}: {},

	// cli / ui methods
	{"GET", "/v1/general/cli-config"}:                                          {},
	{"GET", "/v1/general/cloud-platform/:cloud_platform/regions"}:              {},
	{"POST", "/v1/vcs/webhooks/:subscription_id/events"}:                       {},
	{"POST", "/v1/event-ingress/:ingress_key"}:                                 {},
	{"POST", "/v1/installs/:install_id/phone-home/:phone_home_id"}:             {},
	{"POST", "/v1/installs/:install_id/phone-home/:phone_home_id/deprovision"}: {},

	// aws marketplace: buyers arrive from AWS Marketplace without a Nuon token. Each
	// handler verifies the registration token, phone home token, or events token.
	{"POST", "/v1/aws-marketplace/agreement-check"}:       {},
	{"POST", "/v1/aws-marketplace/events/:connection_id"}: {},
	{"GET", "/v1/aws-marketplace/fulfillment"}:            {},
	{"POST", "/v1/aws-marketplace/fulfillment"}:           {},
	{"GET", "/v1/aws-marketplace/launch"}:                 {},
	{"POST", "/v1/aws-marketplace/launch"}:                {},

	// oidc workload identity federation: trust is established by verifying
	// the presented OIDC token against org trust policies
	{"POST", "/v1/oidc/token"}: {},

	// runner auth: must be accessible w/out a token
	{"POST", "/v1/runner-auth/aws"}:                   {},
	{"POST", "/v1/runner-auth/aws/sts"}:               {},
	{"POST", "/v1/runner-auth/gcp"}:                   {},
	{"POST", "/v1/runner-auth/azure"}:                 {},
	{"POST", "/v1/runner-auth/aws-iid"}:               {},
	{"GET", "/v1/runners/:runner_id/public-settings"}: {},
}

// gated by PublicRunnerProcessShutdowns so pre-auth runners can still be shut down.
var publicRunnerProcessShutdownsEndpoint = [2]string{
	"GET", "/v1/runners/:runner_id/processes/:process_id/shutdowns",
}

type middleware struct {
	l                            *zap.Logger
	publicRunnerProcessShutdowns bool
}

type Params struct {
	fx.In

	L   *zap.Logger
	Cfg *internal.Config
}

func (m middleware) Name() string {
	return "public"
}

func (m middleware) Handler() gin.HandlerFunc {
	return func(ctx *gin.Context) {
		method := ctx.Request.Method
		// full path will return the _matched_ path, such as `/v1/sandboxes/:id`
		path := ctx.FullPath()
		key := [2]string{
			method,
			path,
		}
		if m.isPublic(key) {
			m.l.Debug("marking request as public", zap.String("endpoint", fmt.Sprintf("%s:%s", method, path)))
			cctx.SetPublicContext(ctx, true)
			return
		}

		wildcardKey := [2]string{
			method,
			"*",
		}
		if m.isPublic(wildcardKey) {
			m.l.Debug("marking request as public due to wildcard", zap.String("endpoint", fmt.Sprintf("%s:%s", method, path)))
			cctx.SetPublicContext(ctx, true)
			return
		}

		wildcardKey = [2]string{
			"*",
			path,
		}
		if m.isPublic(wildcardKey) {
			m.l.Debug("marking request as public due to wildcard", zap.String("endpoint", fmt.Sprintf("%s:%s", method, path)))
			cctx.SetPublicContext(ctx, true)
			return
		}

		cctx.SetPublicContext(ctx, false)
	}
}

func (m middleware) isPublic(key [2]string) bool {
	if _, found := publicEndpointList[key]; found {
		return true
	}
	return m.publicRunnerProcessShutdowns && key == publicRunnerProcessShutdownsEndpoint
}

func New(params Params) *middleware {
	return &middleware{
		l:                            params.L,
		publicRunnerProcessShutdowns: params.Cfg.PublicRunnerProcessShutdowns,
	}
}

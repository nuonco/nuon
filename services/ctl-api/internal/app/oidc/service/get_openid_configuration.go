package service

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
)

// @ID GetOpenIDConfiguration
// @Summary Get OIDC discovery document
// @Description Returns the OIDC discovery document cloud providers use to federate to this control plane.
// @Tags oidc
// @Produce json
// @Success 200 {object} oidcissuer.DiscoveryDocument
// @Failure 503 {object} stderr.ErrResponse
// @Router /.well-known/openid-configuration [GET]
func (s *service) GetOpenIDConfiguration(ctx *gin.Context) {
	if s.issuer == nil {
		ctx.JSON(http.StatusServiceUnavailable, stderr.ErrResponse{
			Error:       "OIDC discovery is unavailable",
			Description: "OIDC discovery is unavailable",
		})
		return
	}

	// Cloud providers reject a discovery document whose issuer is not the URL they fetched.
	issuer := s.issuer
	if s.marketplaceIssuer != nil && strings.EqualFold(ctx.Request.Host, s.marketplaceHost) {
		issuer = s.marketplaceIssuer
	}
	ctx.JSON(http.StatusOK, issuer.DiscoveryDocument())
}

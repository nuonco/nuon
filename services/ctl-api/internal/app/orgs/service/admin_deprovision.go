package service

import (
	"errors"
	"io"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/nuonco/nuon/services/ctl-api/internal/app/orgs/helpers"
	orgdeprovision "github.com/nuonco/nuon/services/ctl-api/internal/app/orgs/signals/deprovision"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
)

type AdminDeprovisionOrgRequest struct {
	Force bool `json:"force"`
}

// @ID						AdminDeprovisionOrg
// @Summary				deprovision an org, but keep it in the database
// @Description.markdown	deprovision_org.md
// @Param					org_id	path	string	true	"org ID for your current org"
// @Tags					orgs/admin
// @Security				AdminEmail
// @Accept					json
// @Param					req	body	AdminDeprovisionOrgRequest	true	"Input"
// @Produce				json
// @Success				201	{string}	ok
// @Router					/v1/orgs/{org_id}/admin-deprovision [POST]
func (s *service) AdminDeprovisionOrg(ctx *gin.Context) {
	orgID := ctx.Param("org_id")
	org, err := s.adminGetOrg(ctx, orgID)
	if err != nil {
		ctx.Error(err)
		return
	}

	var req AdminDeprovisionOrgRequest
	if err := ctx.ShouldBindJSON(&req); err != nil && !errors.Is(err, io.EOF) {
		ctx.Error(stderr.NewInvalidRequest(err))
		return
	}

	// App deletion is handled by the deprovision signal automatically.
	// The signal will fail if any apps still have installs that need to be forgotten first.
	if err := s.helpers.EnqueueOrgSignal(ctx, helpers.EnqueueOrgSignalParams{
		OrgID:  org.ID,
		Signal: &orgdeprovision.Signal{OrgID: org.ID, Force: req.Force},
	}); err != nil {
		ctx.Error(err)
		return
	}

	ctx.JSON(http.StatusOK, true)
}

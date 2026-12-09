package service

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
)

// @ID						LockTerraformWorkspace
// @Summary				lock terraform state
// @Description.markdown	lock_terraform_workspace.md
// @Param					workspace_id	path	string	true	"workspace ID"
// @Param job_id 				query	string	false	"job ID"
// @Tags					runners,runners/runner
// @Accept					json
// @Produce				json
// @Security				APIKey
// @Security				OrgID
// @Param					body body interface{} true "terraform workspace lock "
// @Failure				400	{object}	stderr.ErrResponse
// @Failure				401	{object}	stderr.ErrResponse
// @Failure				403	{object}	stderr.ErrResponse
// @Failure				404	{object}	stderr.ErrResponse
// @Failure				500	{object}	stderr.ErrResponse
// @Success				200	{object}	app.TerraformWorkspaceState
// @Router					/v1/terraform-workspaces/{workspace_id}/lock [post]
func (s *service) LockTerraformWorkspace(ctx *gin.Context) {
	workspaceID := ctx.Param("workspace_id")
	if workspaceID == "" {
		ctx.Error(stderr.ErrInvalidRequest{
			Err: errors.New("workspace_id was not set"),
		})
		return
	}

	// Validate workspace belongs to org
	if _, err := s.getWorkspace(ctx, workspaceID); err != nil {
		ctx.Error(fmt.Errorf("unable to get workspace: %w", err))
		return
	}

	// keeping jobID optional to remain backwards compatible for old runners
	jobID := ctx.Query("job_id")
	var sJobID *string
	if jobID != "" {
		sJobID = &jobID
	}

	var lock app.TerraformLock
	if err := ctx.ShouldBindJSON(&lock); err != nil {
		ctx.Error(stderr.NewInvalidRequest(err))
		return
	}

	_, err := s.helpers.LockWorkspace(ctx.Request.Context(), workspaceID, sJobID, &lock)
	if err != nil {
		ctx.Error(fmt.Errorf("unable to lock workspace: %w", err))
		return
	}

	ctx.JSON(http.StatusOK, "")
}

package service

import (
	"fmt"
	"net/http"

	"github.com/gin-gonic/gin"
)

type BackfillRunnerCloudIdentitiesResponse struct {
	Installs    int      `json:"installs"`
	Bound       int      `json:"bound"`
	Skipped     []string `json:"skipped"`
	WithoutRole []string `json:"without_role"`
}

// @ID						AdminBackfillOrgRunnerCloudIdentities
// @Summary				backfill runner cloud identities for an org
// @Description			Creates the runner cloud identity binding for every AWS install runner in the org that does not have one. The binding is the account, region and runner role that POST /v1/runner-auth/aws/sts checks a runner against. The account and region come from the install; the runner role is the runner_iam_role_arn in the install stack's outputs and is only bound when it is an IAM role in the install's account. An install with no target account is skipped and listed in the response; run the phone home backfill first to give it one. An install whose stack has not reported a usable runner role is listed in without_role. Idempotent.
// @Param					org_id	path	string	true	"org ID"
// @Tags					orgs/admin
// @Security				AdminEmail
// @Accept					json
// @Produce				json
// @Success				200	{object}	BackfillRunnerCloudIdentitiesResponse
// @Router					/v1/orgs/{org_id}/admin-backfill-runner-cloud-identities [POST]
func (s *service) AdminBackfillOrgRunnerCloudIdentities(ctx *gin.Context) {
	org, err := s.getOrg(ctx, ctx.Param("org_id"))
	if err != nil {
		ctx.Error(fmt.Errorf("unable to get org: %w", err))
		return
	}

	res, err := s.runnersHelpers.BackfillOrgRunnerCloudIdentities(ctx, org.ID)
	if err != nil {
		ctx.Error(err)
		return
	}

	ctx.JSON(http.StatusOK, BackfillRunnerCloudIdentitiesResponse(*res))
}

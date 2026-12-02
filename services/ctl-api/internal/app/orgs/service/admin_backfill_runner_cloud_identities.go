package service

import (
	"fmt"
	"net/http"

	"github.com/gin-gonic/gin"

	runnershelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/runners/helpers"
)

// @ID						AdminBackfillOrgRunnerCloudIdentities
// @Summary				backfill runner cloud identities for an org
// @Description			Creates the runner cloud identity binding for every AWS install runner in the org that does not have one. The binding is the account, region and runner role that POST /v1/runner-auth/aws/sts checks a runner against. The account and region come from the install; the runner role is the runner_iam_role_arn in the install stack's outputs and is only bound when it is an IAM role in the bound account. A runner can only authenticate once it is counted in with_role: bound counts every runner with a binding, including those listed in without_role and stale. skipped lists installs that could not be bound and why; run the phone home backfill first for one with no target account. without_role lists bound runners whose role was not accepted and why. stale lists runners whose existing binding no longer matches the install's account or region; these are left untouched unless reconcile=true, which rebinds them to the install's account and region and clears a runner role bound under another account. failed lists installs or runners that errored; the rest of the org is still processed. Pass install_id to limit the backfill to one install in the org. Idempotent.
// @Param					org_id		path	string	true	"org ID"
// @Param					install_id	query	string	false	"limit the backfill to one install in the org"
// @Param					reconcile	query	bool	false	"rebind runners whose binding no longer matches the install"
// @Tags					orgs/admin
// @Security				AdminEmail
// @Accept					json
// @Produce				json
// @Success				200	{object}	runnershelpers.RunnerCloudIdentityBackfill
// @Router					/v1/orgs/{org_id}/admin-backfill-runner-cloud-identities [POST]
func (s *service) AdminBackfillOrgRunnerCloudIdentities(ctx *gin.Context) {
	org, err := s.getOrg(ctx, ctx.Param("org_id"))
	if err != nil {
		ctx.Error(fmt.Errorf("unable to get org: %w", err))
		return
	}

	res, err := s.runnersHelpers.BackfillOrgRunnerCloudIdentities(ctx, org.ID, runnershelpers.RunnerCloudIdentityBackfillOptions{
		InstallID: ctx.Query("install_id"),
		Reconcile: ctx.Query("reconcile") == "true",
	})
	if err != nil {
		ctx.Error(err)
		return
	}

	ctx.JSON(http.StatusOK, res)
}

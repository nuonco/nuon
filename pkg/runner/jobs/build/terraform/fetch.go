package terraform

import (
	"context"

	"github.com/pkg/errors"

	"github.com/nuonco/nuon/sdks/nuon-runner-go/models"

	plantypes "github.com/nuonco/nuon/pkg/plans/types"
	"github.com/nuonco/nuon/pkg/runner/managedregistry"
)

func (h *handler) Fetch(ctx context.Context, job *models.AppRunnerJob, jobExecution *models.AppRunnerJobExecution) error {
	h.state = &handlerState{}

	cp, err := h.apiClient.GetJobCompositePlan(ctx, job.ID)
	if err != nil {
		return errors.Wrap(err, "unable to get job plan")
	}

	composite, err := plantypes.CompositePlanFromAny(cp)
	if err != nil {
		return errors.Wrap(err, "unable to parse composite plan")
	}
	if composite.BuildPlan == nil {
		return errors.New("composite plan missing build plan")
	}
	plan := composite.BuildPlan

	h.state.plan = plan
	h.state.jobID = job.ID
	h.state.jobExecutionID = jobExecution.ID
	h.state.cfg = plan.TerraformBuildPlan
	h.state.regCfg = plan.Dst
	if err := managedregistry.Resolve(ctx, h.apiClient, job.ID, h.state.regCfg); err != nil {
		return err
	}
	h.state.resultTag = job.OwnerID
	return nil
}

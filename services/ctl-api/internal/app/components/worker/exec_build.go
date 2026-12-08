package worker

import (
	"encoding/json"
	"fmt"

	"go.temporal.io/sdk/workflow"

	"github.com/pkg/errors"

	plantypes "github.com/nuonco/nuon/pkg/plans/types"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/components/worker/activities"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/components/worker/plan"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
	sharedactivities "github.com/nuonco/nuon/services/ctl-api/internal/pkg/workflows/activities"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/workflows/controlplanejob"
)

func (w *Workflows) execBuild(ctx workflow.Context, compID, buildID string, currentApp *app.App, sandboxMode bool) (retErr error) {
	comp, err := activities.AwaitGetComponent(ctx, activities.GetComponentRequest{
		ComponentID: compID,
	})
	if err != nil {
		return fmt.Errorf("unable to get component: %w", err)
	}

	logStreamID, err := cctx.GetLogStreamIDWorkflow(ctx)
	if err != nil {
		return err
	}

	// Create the runner job early so it appears in the dashboard even if policy evaluation fails
	runnerJob, err := activities.AwaitCreateBuildJob(ctx, &activities.CreateBuildJobRequest{
		BuildID:     buildID,
		Op:          app.RunnerJobOperationTypeBuild,
		Type:        comp.Type.BuildJobType(),
		LogStreamID: logStreamID,
		Metadata: map[string]string{
			"component_id":       comp.ID,
			"component_build_id": buildID,
			"component_name":     comp.Name,
			"app_id":             currentApp.ID,
		},
	})
	if err != nil {
		return fmt.Errorf("unable to create job: %w", err)
	}
	defer func() {
		if retErr == nil {
			return
		}
		failureCtx, cancel := workflow.NewDisconnectedContext(ctx)
		defer cancel()
		if err := w.failQueuedRunnerJob(failureCtx, runnerJob.ID, truncateErrorMessage("build failed before job execution", retErr)); err != nil {
			retErr = fmt.Errorf("%w; unable to persist queued job failure: %v", retErr, err)
		}
	}()

	pinnedDigest := ""
	if comp.Type == app.ComponentTypeExternalImage {
		digest, err := w.evaluateExternalImagePolicy(ctx, buildID, runnerJob.ID, comp.Name)
		if err != nil {
			return err
		}
		pinnedDigest = digest
	}

	runPlan, err := plan.AwaitCreateComponentBuildPlan(ctx, &plan.CreateComponentBuildPlanRequest{
		ComponentID:              comp.ID,
		ComponentBuildID:         buildID,
		WorkflowID:               fmt.Sprintf("%s-create-build-plan", workflow.GetInfo(ctx).WorkflowExecution.ID),
		ManagementACRRegistryURL: w.cfg.ManagementACRRegistryURL,
		PinnedSourceDigest:       pinnedDigest,
	})
	if err != nil {
		return errors.Wrap(err, "unable to create plan")
	}

	if err := sharedactivities.EnsureContainerImagePullAuth(ctx, runPlan); err != nil {
		return err
	}

	planJSON, err := json.Marshal(runPlan)
	if err != nil {
		return fmt.Errorf("unable to convert plan to json: %w", err)
	}

	if err := activities.AwaitSaveRunnerJobPlan(ctx, &activities.SaveRunnerJobPlanRequest{
		JobID:    runnerJob.ID,
		PlanJSON: string(planJSON),
		CompositePlan: plantypes.CompositePlan{
			BuildPlan: runPlan,
		},
	}); err != nil {
		return fmt.Errorf("unable to save runner job plan: %w", err)
	}

	// wait for the job
	if err := w.updateBuildStatus(ctx, buildID, app.ComponentBuildStatusBuilding, "building"); err != nil {
		return err
	}
	err = controlplanejob.AwaitExecuteControlPlaneJob(ctx, &controlplanejob.ExecuteRequest{JobID: runnerJob.ID}, &workflow.ChildWorkflowOptions{
		WorkflowID: fmt.Sprintf("control-plane-%s-execute-job-%s", comp.ID, runnerJob.ID),
	})
	if runPlan.ContainerImagePullPlan != nil {
		w.updateBuildSignatureVerification(ctx, buildID, runnerJob.ID, runPlan.ContainerImagePullPlan, err == nil)
	}
	if err != nil {
		return fmt.Errorf("build job failed: %w", err)
	}

	if comp.Type == app.ComponentTypeHelmChart {
		if err := w.evaluateHelmBuildPolicy(ctx, buildID, runnerJob.ID, comp.Name); err != nil {
			return err
		}
	}

	return w.updateBuildStatus(ctx, buildID, app.ComponentBuildStatusActive, "build is active and ready to be deployed")
}

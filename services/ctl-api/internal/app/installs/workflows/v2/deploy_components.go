package v2

import (
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pkg/errors"
	"go.temporal.io/sdk/workflow"

	"github.com/nuonco/nuon/pkg/generics"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/installs/signals/awaitrunnerhealthy"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/installs/worker/activities"
)

func DeployAllComponents(ctx workflow.Context, flw *app.Workflow) (*app.GenerateStepsResult, error) {
	installID := generics.FromPtrStr(flw.Metadata["install_id"])
	install, err := activities.AwaitGetByInstallID(ctx, installID)
	if err != nil {
		return nil, errors.Wrap(err, "unable to get install")
	}
	if err := failIfPinnedAppConfigMoved(install, flw); err != nil {
		return nil, err
	}

	steps := make([]*app.WorkflowStep, 0)
	sg := newStepGroup(flw)

	// Eager group — returned early so execution can start immediately.
	sg.nextGroupEager()

	step, err := sg.installSignalStep(ctx, installID, "runner healthy", pgtype.Hstore{}, &awaitrunnerhealthy.Signal{
		InstallID: installID,
		Mode:      awaitrunnerhealthy.ModeRequireActive,
	}, flw.PlanOnly)
	if err != nil {
		return nil, err
	}
	steps = append(steps, step)

	// Remaining groups — fetch dependencies needed for component deploys.
	appCfg, err := activities.AwaitGetAppConfigByID(ctx, install.AppConfigID)
	if err != nil {
		return nil, errors.Wrap(err, "unable to get app config")
	}

	awData, err := activities.AwaitGetActionWorkflows(ctx, &activities.GetActionWorkflows{
		InstallID: installID,
	})
	if err != nil {
		return nil, errors.Wrap(err, "unable to get action workflows")
	}

	componentIDs, err := activities.AwaitGetAppGraph(ctx, activities.GetAppGraphRequest{
		InstallID:   install.ID,
		AppConfigID: install.AppConfigID,
	})
	if err != nil {
		return nil, errors.Wrap(err, "unable to get install graph")
	}

	dg := newGenCtx(sg, flw, installID, appCfg, awData, WithInstallInputs(install.CurrentInstallInputs))

	var lifecycleSteps []*app.WorkflowStep
	if !flw.PlanOnly {
		lifecycleSteps, err = getLifecycleActionsSteps(ctx, dg, app.ActionWorkflowTriggerTypePreDeployAllComponents)
		if err != nil {
			return nil, err
		}
		steps = append(steps, lifecycleSteps...)
	}

	deploy := getComponentDeploySteps
	if !flw.PlanOnly && workflow.GetVersion(ctx, "component-deploy-waves-v1", workflow.DefaultVersion, 1) != workflow.DefaultVersion {
		enabled, err := activities.AwaitHasOrgFeature(ctx, activities.HasOrgFeatureRequest{
			OrgID: install.OrgID, Feature: string(app.OrgFeatureComponentDeployWaves),
		})
		if err != nil {
			return nil, err
		}
		if enabled {
			deploy = getComponentDAGDeploySteps
		}
	}
	deploySteps, err := deploy(ctx, dg, componentIDs)
	if err != nil {
		return nil, err
	}

	steps = append(steps, deploySteps...)

	if !flw.PlanOnly {
		lifecycleSteps, err = getLifecycleActionsSteps(ctx, dg, app.ActionWorkflowTriggerTypePostDeployAllComponents)
		if err != nil {
			return nil, err
		}
		steps = append(steps, lifecycleSteps...)
	}
	return sg.Result(steps), nil
}

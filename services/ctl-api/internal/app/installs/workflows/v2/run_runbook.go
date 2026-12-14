package v2

import (
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pkg/errors"
	"go.temporal.io/sdk/workflow"

	"github.com/nuonco/nuon/pkg/generics"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/installs/signals/actionworkflowrun"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/installs/signals/componentdeployapplyplan"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/installs/signals/componentdeploysyncandplan"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/installs/signals/componentsyncimage"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/installs/signals/componentteardownapplyplan"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/installs/signals/componentteardownsyncandplan"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/installs/signals/deprovisionsandboxapplyplan"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/installs/signals/deprovisionsandboxplan"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/installs/signals/executeactionworkflow"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/installs/signals/reprovisionsandboxapplyplan"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/installs/signals/reprovisionsandboxplan"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/installs/signals/syncsecrets"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/installs/signals/waitforevent"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/installs/worker/activities"
	dbgenerics "github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/generics"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/signal"
)

func RunRunbook(ctx workflow.Context, flw *app.Workflow) (*app.GenerateStepsResult, error) {
	sg := newStepGroup(flw)

	installID := flw.OwnerID
	if flw.OwnerType != "installs" {
		return nil, errors.New("invalid owner set on workflow")
	}

	steps := make([]*app.WorkflowStep, 0)

	runbookConfigID, ok := flw.Metadata["runbook_config_id"]
	if !ok {
		return nil, errors.New("runbook_config_id is not set on the workflow metadata")
	}

	rbConfig, err := activities.AwaitGetRunbookConfigByID(ctx, activities.GetRunbookConfigByIDRequest{
		RunbookConfigID:   generics.FromPtrStr(runbookConfigID),
		InstallWorkflowID: flw.ID,
	})
	if err != nil {
		return nil, errors.Wrap(err, "unable to get runbook config")
	}

	stepSelections, err := activities.AwaitGetRunbookStepSelections(ctx, activities.GetRunbookStepSelectionsRequest{
		InstallWorkflowID: flw.ID,
	})
	if err != nil {
		return nil, errors.Wrap(err, "unable to get runbook step selections")
	}

	// filter out disabled steps to not add them to final workflow
	disabledSteps := make(map[string]struct{})
	for _, sel := range stepSelections {
		if !sel.Enabled {
			disabledSteps[sel.StepID] = struct{}{}
		}
	}

	runbookSteps := rbConfig.Steps
	if len(disabledSteps) > 0 {
		runbookSteps = make([]app.RunbookStepConfig, 0, len(rbConfig.Steps))
		for _, stepCfg := range rbConfig.Steps {
			if _, off := disabledSteps[stepCfg.ID]; off {
				continue
			}
			runbookSteps = append(runbookSteps, stepCfg)
		}
	}

	install, err := activities.AwaitGetByInstallID(ctx, installID)
	if err != nil {
		return nil, errors.Wrap(err, "unable to get install")
	}
	if err := failIfPinnedAppConfigMoved(install, flw); err != nil {
		return nil, err
	}
	targets, err := flw.ExecutionTargets()
	if err != nil {
		return nil, err
	}
	if targets != nil {
		if err := targets.CheckInstall(install); err != nil {
			return nil, err
		}
		if targets.RunbookConfigID != rbConfig.ID || rbConfig.OrgID != targets.OrgID || rbConfig.AppID != targets.AppID || rbConfig.AppConfigID != targets.AppConfigID {
			return nil, errors.New("runbook config does not match prepared targets")
		}
	}

	var enabledInputs map[string]*string
	if install.CurrentInstallInputs != nil {
		enabledInputs = install.CurrentInstallInputs.Values
	}

	// pin the build lookup to the config this run was generated against, not
	// whatever the install points at by the time the step executes
	rbAppCfg, err := activities.AwaitGetAppConfigByID(ctx, install.AppConfigID)
	if err != nil {
		return nil, errors.Wrap(err, "unable to get app config")
	}
	if targets != nil {
		if err := hydrateRunbookComponentTargets(rbAppCfg, targets); err != nil {
			return nil, err
		}
	}
	cccIDByComp := make(map[string]string, len(rbAppCfg.ComponentConfigConnections))
	for i := range rbAppCfg.ComponentConfigConnections {
		ccc := &rbAppCfg.ComponentConfigConnections[i]
		cccIDByComp[ccc.ComponentID] = ccc.ID
	}

	var lifecycleActions []*app.InstallActionWorkflow
	lifecycleActionsLoaded := false
	lifecycleGenCtx := func(stepCfg *app.RunbookStepConfig, stepWorkflow *app.Workflow) (*genCtx, error) {
		if !stepCfg.RunLifecycleActions {
			return nil, nil
		}
		if !lifecycleActionsLoaded {
			actions, err := runbookActionWorkflows(ctx, installID, targets)
			if err != nil {
				return nil, err
			}
			lifecycleActions, lifecycleActionsLoaded = actions, true
		}
		return newGenCtx(sg, stepWorkflow, installID, rbAppCfg, lifecycleActions, WithInstallInputs(install.CurrentInstallInputs)), nil
	}

	// Generate steps for each runbook step
	for _, stepCfg := range runbookSteps {
		stepWorkflow := runbookStepWorkflow(flw, &stepCfg)
		lifecycle, err := lifecycleGenCtx(&stepCfg, stepWorkflow)
		if err != nil {
			return nil, errors.Wrapf(err, "unable to load lifecycle actions for step %s", stepCfg.Name)
		}
		if targets != nil && (stepCfg.Type == app.RunbookStepTypeComponentDeploy || stepCfg.Type == app.RunbookStepTypeComponentTearDown) {
			ids, ok := targets.StepComponents[stepCfg.ID]
			if !ok || len(ids) == 0 {
				return nil, errors.New("missing prepared runbook component targets")
			}
			for _, id := range ids {
				var childSteps []*app.WorkflowStep
				if stepCfg.Type == app.RunbookStepTypeComponentDeploy {
					childSteps, err = runbookDeploySingleComponent(ctx, installID, id, stepCfg.Name, sg, stepWorkflow, lifecycle, enabledInputs, cccIDByComp, rbAppCfg)
				} else {
					childSteps, err = runbookTearDownSingleComponent(ctx, installID, id, stepCfg.Name, sg, flw, lifecycle, priorRunbookDeployType(steps, rbAppCfg, id))
				}
				if err != nil {
					return nil, err
				}
				steps = append(steps, childSteps...)
			}
			continue
		}
		switch stepCfg.Type {
		case app.RunbookStepTypeComponentDeploy:
			deploySteps, err := runbookDeploySteps(ctx, installID, &stepCfg, sg, stepWorkflow, lifecycle, enabledInputs, cccIDByComp)
			if err != nil {
				return nil, errors.Wrapf(err, "unable to generate deploy step %s", stepCfg.Name)
			}
			steps = append(steps, deploySteps...)

		case app.RunbookStepTypeComponentTearDown:
			tdSteps, err := runbookTearDownSteps(ctx, installID, &stepCfg, sg, flw, lifecycle)
			if err != nil {
				return nil, errors.Wrapf(err, "unable to generate tear-down step %s", stepCfg.Name)
			}
			steps = append(steps, tdSteps...)

		case app.RunbookStepTypeAction:
			actionStep, err := runbookActionStep(ctx, installID, &stepCfg, flw, sg)
			if err != nil {
				return nil, errors.Wrapf(err, "unable to generate action step %s", stepCfg.Name)
			}
			steps = append(steps, actionStep)

		case app.RunbookStepTypeSandboxReprovision,
			app.RunbookStepTypeSandboxDeprovision:
			sbxSteps, err := runbookSandboxLifecycleSteps(ctx, installID, &stepCfg, stepWorkflow, sg, install, lifecycle)
			if err != nil {
				return nil, errors.Wrapf(err, "unable to generate sandbox %s step %s", stepCfg.Type, stepCfg.Name)
			}
			steps = append(steps, sbxSteps...)
		case app.RunbookStepTypeSyncSecrets:
			syncSteps, err := runbookSyncSecretsSteps(ctx, installID, &stepCfg, stepWorkflow, sg, lifecycle)
			if err != nil {
				return nil, errors.Wrapf(err, "unable to generate sync secrets step %s", stepCfg.Name)
			}
			steps = append(steps, syncSteps...)
		case app.RunbookStepTypeWaitForEvent:
			sg.nextGroupNamed(fmt.Sprintf("wait for event: %s", stepCfg.Name))
			waitStep, err := sg.installSignalStep(ctx, installID, stepCfg.Name, pgtype.Hstore{}, &waitforevent.Signal{InstallID: installID, TriggerID: stepCfg.TriggerID, EventTypes: stepCfg.EventTypes, Filters: stepCfg.Filters, WaitTimeout: stepCfg.Timeout}, false)
			if err != nil {
				return nil, errors.Wrapf(err, "unable to generate wait-for-event step %s", stepCfg.Name)
			}
			steps = append(steps, waitStep)
		}
	}

	return sg.Result(steps), nil
}

func runbookStepWorkflow(flw *app.Workflow, stepCfg *app.RunbookStepConfig) *app.Workflow {
	effective := *flw
	if stepCfg.PlanOnly && (stepCfg.Type == app.RunbookStepTypeComponentDeploy || stepCfg.Type == app.RunbookStepTypeSandboxReprovision) {
		effective.PlanOnly = true
	}
	return &effective
}

func runbookDeploySteps(ctx workflow.Context, installID string, stepCfg *app.RunbookStepConfig, sg *stepGroup, flw *app.Workflow, lifecycle *genCtx, enabledInputs map[string]*string, cccIDByComp map[string]string) ([]*app.WorkflowStep, error) {
	// Find the primary component by name
	component, err := activities.AwaitGetComponentByName(ctx, activities.GetComponentByNameRequest{
		InstallID:     installID,
		ComponentName: stepCfg.ComponentName,
	})
	if err != nil {
		return nil, errors.Wrapf(err, "unable to find component %s", stepCfg.ComponentName)
	}

	result := make([]*app.WorkflowStep, 0)

	if stepCfg.DeployDependents {
		// Forward graph walk from the target component returns the component itself
		// plus its transitive dependents (downstream subgraph), in dependency order.
		componentIDs, err := activities.AwaitGetAppComponentGraph(ctx, activities.GetAppComponentGraphRequest{
			InstallID:   installID,
			ComponentID: component.ID,
		})
		if err != nil {
			return nil, errors.Wrap(err, "unable to get component dependents graph")
		}

		for _, compID := range componentIDs {
			depSteps, err := runbookDeploySingleComponent(ctx, installID, compID, stepCfg.Name, sg, flw, lifecycle, enabledInputs, cccIDByComp)
			if err != nil {
				return nil, errors.Wrapf(err, "unable to deploy dependent %s", compID)
			}
			result = append(result, depSteps...)
		}
	} else {
		steps, err := runbookDeploySingleComponent(ctx, installID, component.ID, stepCfg.Name, sg, flw, lifecycle, enabledInputs, cccIDByComp)
		if err != nil {
			return nil, err
		}
		result = append(result, steps...)
	}

	return result, nil
}

func runbookDeploySingleComponent(ctx workflow.Context, installID, componentID, stepName string, sg *stepGroup, flw *app.Workflow, lifecycle *genCtx, enabledInputs map[string]*string, cccIDByComp map[string]string, preparedConfig ...*app.AppConfig) ([]*app.WorkflowStep, error) {
	installComp, err := activities.AwaitGetInstallComponent(ctx, activities.GetInstallComponentRequest{
		InstallID:   installID,
		ComponentID: componentID,
	})
	if err != nil {
		return nil, errors.Wrap(err, "unable to get install component")
	}
	targets, err := flw.ExecutionTargets()
	if err != nil {
		return nil, err
	}

	var installComponentID string
	if installComp != nil {
		installComponentID = installComp.ID
	}

	component, err := activities.AwaitGetComponentByComponentID(ctx, componentID)
	if err != nil {
		return nil, errors.Wrap(err, "unable to get component")
	}
	if len(preparedConfig) > 0 {
		found := false
		for _, ccc := range preparedConfig[0].ComponentConfigConnections {
			if ccc.ComponentID == componentID {
				component = &ccc.Component
				component.Type = ccc.Type
				component.ComponentConfigs = []app.ComponentConfigConnection{ccc}
				found = true
				break
			}
		}
		if !found {
			return nil, errors.New("component is not in the prepared runbook config")
		}
	}

	name := fmt.Sprintf("%s/%s", stepName, component.Name)
	result := make([]*app.WorkflowStep, 0)

	// Install inputs are the source of truth for toggleable components: a
	// component disabled on this install is skipped rather than deployed, even
	// when a runbook step names it explicitly. The config preload leaves
	// Component.Name empty, and enablement keys the toggle off that name.
	var latestConfig *app.ComponentConfigConnection
	if len(component.ComponentConfigs) > 0 {
		latestConfig = &component.ComponentConfigs[0]
		if latestConfig.Component.Name == "" {
			latestConfig.Component.Name = component.Name
		}
	}
	if !componentEnabledFromInputs(enabledInputs, latestConfig) {
		sg.nextGroupNamed(fmt.Sprintf("deploy: %s (skipped)", name))
		skipStep, err := sg.installSignalStep(ctx, installID, fmt.Sprintf("skipped %s — component disabled", name), pgtype.Hstore{
			"reason": generics.ToPtr(fmt.Sprintf("%s is disabled on this install. Enable it in your install config ([component_toggles] %s = true) or via the dashboard before it will deploy.", component.Name, component.Name)),
		}, nil, flw.PlanOnly)
		if err != nil {
			return nil, errors.Wrap(err, "unable to create skip step")
		}
		return append(result, skipStep), nil
	}

	if unsupportedComponentType(*component) {
		sg.nextGroupNamed(fmt.Sprintf("deploy: %s (skipped)", name))
		skipStep, err := unsupportedComponentTypeSkipStep(ctx, sg, installID, *component, fmt.Sprintf("skipped deploy %s", name))
		if err != nil {
			return nil, err
		}
		return append(result, skipStep), nil
	}

	if targets != nil {
		if err := targets.CheckComponent(componentID, installComp); err != nil {
			return nil, err
		}
	}

	if component.Type.IsImage() {
		if flw.PlanOnly {
			sg.nextGroupNamed(fmt.Sprintf("drift check: %s (skipped)", name))
			skipStep, err := sg.installSignalStep(ctx, installID, fmt.Sprintf("skipped image drift check %s", name), pgtype.Hstore{
				"reason": generics.ToPtr("image components do not have infrastructure drift to check"),
			}, nil, true)
			if err != nil {
				return nil, errors.Wrap(err, "unable to create image drift skip step")
			}
			return append(result, skipStep), nil
		}
		actionDepSyncSteps, err := runbookComponentActionImageSyncSteps(ctx, lifecycle, component, app.ActionWorkflowTriggerTypePreDeployComponent, app.ActionWorkflowTriggerTypePostDeployComponent)
		if err != nil {
			return nil, err
		}
		result = append(result, actionDepSyncSteps...)

		sg.nextGroupNamed(fmt.Sprintf("deploy: %s (sync)", name))
		preSteps, err := runbookComponentLifecycleSteps(ctx, lifecycle, component, app.ActionWorkflowTriggerTypePreDeployComponent)
		if err != nil {
			return nil, err
		}
		result = append(result, preSteps...)

		syncStep, err := sg.installSignalStep(ctx, installID, fmt.Sprintf("sync %s", name), pgtype.Hstore{}, &componentsyncimage.Signal{
			InstallComponentID:          installComponentID,
			InstallID:                   installID,
			ComponentID:                 componentID,
			ComponentConfigConnectionID: cccIDByComp[componentID],
			Role:                        flw.Role,
		}, flw.PlanOnly)
		if err != nil {
			return nil, err
		}
		result = append(result, syncStep)

		postSteps, err := runbookComponentLifecycleSteps(ctx, lifecycle, component, app.ActionWorkflowTriggerTypePostDeployComponent)
		if err != nil {
			return nil, err
		}
		result = append(result, postSteps...)
	} else {
		actionDepSyncSteps, err := runbookComponentActionImageSyncSteps(ctx, lifecycle, component, app.ActionWorkflowTriggerTypePreDeployComponent, app.ActionWorkflowTriggerTypePostDeployComponent)
		if err != nil {
			return nil, err
		}
		result = append(result, actionDepSyncSteps...)

		sg.nextGroupNamed(fmt.Sprintf("deploy: %s", name))
		preSteps, err := runbookComponentLifecycleSteps(ctx, lifecycle, component, app.ActionWorkflowTriggerTypePreDeployComponent)
		if err != nil {
			return nil, err
		}
		result = append(result, preSteps...)

		planStep, err := sg.installSignalStep(ctx, installID, fmt.Sprintf("sync and plan %s", name), pgtype.Hstore{}, &componentdeploysyncandplan.Signal{
			InstallComponentID:          installComponentID,
			InstallID:                   installID,
			ComponentID:                 componentID,
			ComponentConfigConnectionID: cccIDByComp[componentID],
			Role:                        flw.Role,
		}, flw.PlanOnly, WithSkippable(false))
		if err != nil {
			return nil, err
		}

		applyStep, err := sg.installSignalStep(ctx, installID, fmt.Sprintf("apply %s", name), pgtype.Hstore{}, &componentdeployapplyplan.Signal{
			InstallComponentID: installComponentID,
			InstallID:          installID,
			ComponentID:        componentID,
		}, flw.PlanOnly)
		if err != nil {
			return nil, err
		}

		if flw.PlanOnly {
			result = append(result, planStep)
		} else {
			result = append(result, planStep, applyStep)
		}

		postSteps, err := runbookComponentLifecycleSteps(ctx, lifecycle, component, app.ActionWorkflowTriggerTypePostDeployComponent)
		if err != nil {
			return nil, err
		}
		result = append(result, postSteps...)
	}

	return result, nil
}

func runbookComponentLifecycleSteps(ctx workflow.Context, lifecycle *genCtx, comp *app.Component, triggerTyp app.ActionWorkflowTriggerType) ([]*app.WorkflowStep, error) {
	if lifecycle == nil || lifecycle.flw.PlanOnly {
		return nil, nil
	}
	return getComponentLifecycleActionsSteps(ctx, lifecycle, comp, triggerTyp)
}

func runbookComponentActionImageSyncSteps(ctx workflow.Context, lifecycle *genCtx, comp *app.Component, triggerTyps ...app.ActionWorkflowTriggerType) ([]*app.WorkflowStep, error) {
	if lifecycle == nil || lifecycle.flw.PlanOnly {
		return nil, nil
	}
	return getComponentActionImageDepSyncSteps(ctx, lifecycle, comp, triggerTyps...)
}

func runbookTearDownSteps(ctx workflow.Context, installID string, stepCfg *app.RunbookStepConfig, sg *stepGroup, flw *app.Workflow, lifecycle *genCtx) ([]*app.WorkflowStep, error) {
	component, err := activities.AwaitGetComponentByName(ctx, activities.GetComponentByNameRequest{
		InstallID:     installID,
		ComponentName: stepCfg.ComponentName,
	})
	if err != nil {
		return nil, errors.Wrapf(err, "unable to find component %s", stepCfg.ComponentName)
	}

	result := make([]*app.WorkflowStep, 0)

	if stepCfg.TearDownDependents {
		// Reverse forward graph walk: target + transitive dependents, with dependents listed first
		// so children tear down before parents.
		componentIDs, err := activities.AwaitGetAppComponentGraph(ctx, activities.GetAppComponentGraphRequest{
			InstallID:   installID,
			ComponentID: component.ID,
			Reverse:     true,
		})
		if err != nil {
			return nil, errors.Wrap(err, "unable to get component dependents graph")
		}

		for _, compID := range componentIDs {
			depSteps, err := runbookTearDownSingleComponent(ctx, installID, compID, stepCfg.Name, sg, flw, lifecycle)
			if err != nil {
				return nil, errors.Wrapf(err, "unable to tear down dependent %s", compID)
			}
			result = append(result, depSteps...)
		}
	} else {
		steps, err := runbookTearDownSingleComponent(ctx, installID, component.ID, stepCfg.Name, sg, flw, lifecycle)
		if err != nil {
			return nil, err
		}
		result = append(result, steps...)
	}

	return result, nil
}

func priorRunbookDeployType(steps []*app.WorkflowStep, cfg *app.AppConfig, componentID string) app.ComponentType {
	for _, step := range steps {
		if step.QueueSignal == nil {
			continue
		}
		id := ""
		switch sig := step.QueueSignal.Signal.(type) {
		case *componentdeployapplyplan.Signal:
			id = sig.ComponentID
		case *componentsyncimage.Signal:
			id = sig.ComponentID
		}
		if id == componentID {
			for _, ccc := range cfg.ComponentConfigConnections {
				if ccc.ComponentID == componentID {
					return ccc.Type
				}
			}
		}
	}
	return ""
}

func runbookTearDownSingleComponent(ctx workflow.Context, installID, componentID, stepName string, sg *stepGroup, flw *app.Workflow, lifecycle *genCtx, priorDeployType ...app.ComponentType) ([]*app.WorkflowStep, error) {
	installComp, err := activities.AwaitGetInstallComponent(ctx, activities.GetInstallComponentRequest{
		InstallID:   installID,
		ComponentID: componentID,
	})
	if err != nil {
		return nil, errors.Wrap(err, "unable to get install component")
	}

	var installComponentID string
	if installComp != nil {
		installComponentID = installComp.ID
	}

	component, err := activities.AwaitGetComponentByComponentID(ctx, componentID)
	if err != nil {
		return nil, errors.Wrap(err, "unable to get component")
	}
	targets, err := flw.ExecutionTargets()
	if err != nil {
		return nil, err
	}
	if targets != nil {
		if err := targets.CheckComponent(componentID, installComp); err != nil {
			return nil, err
		}
		target, ok := targets.TeardownComponents[componentID]
		if !ok || component.AppID != targets.AppID || component.OrgID != targets.OrgID {
			return nil, errors.New("missing prepared runbook teardown target")
		}
		component.Name = target.Name
		component.Type = target.Type
		if len(priorDeployType) > 0 && !priorDeployType[0].IsImage() && priorDeployType[0].DeployJobType() != app.RunnerJobTypeUnknown {
			component.Type = priorDeployType[0]
		}
	}

	name := fmt.Sprintf("%s/%s", stepName, component.Name)
	result := make([]*app.WorkflowStep, 0)

	// Image components have no infra to destroy; emit a placeholder skip step for visibility.
	if component.Type.IsImage() {
		sg.nextGroupNamed(fmt.Sprintf("tear down: %s (skipped)", name))
		skipStep, err := sg.installSignalStep(ctx, installID, fmt.Sprintf("skipped image tear down %s", name), pgtype.Hstore{
			"reason": generics.ToPtr("skipped image tear down"),
		}, nil, flw.PlanOnly)
		if err != nil {
			return nil, errors.Wrap(err, "unable to create skip step")
		}
		result = append(result, skipStep)
		return result, nil
	}

	if unsupportedComponentType(*component) {
		sg.nextGroupNamed(fmt.Sprintf("tear down: %s (skipped)", name))
		skipStep, err := unsupportedComponentTypeSkipStep(ctx, sg, installID, *component, fmt.Sprintf("skipped tear down %s", name))
		if err != nil {
			return nil, err
		}
		return append(result, skipStep), nil
	}

	actionDepSyncSteps, err := runbookComponentActionImageSyncSteps(ctx, lifecycle, component, app.ActionWorkflowTriggerTypePreTeardownComponent, app.ActionWorkflowTriggerTypePostTeardownComponent)
	if err != nil {
		return nil, err
	}
	result = append(result, actionDepSyncSteps...)

	sg.nextGroupNamed(fmt.Sprintf("tear down: %s", name))
	preSteps, err := runbookComponentLifecycleSteps(ctx, lifecycle, component, app.ActionWorkflowTriggerTypePreTeardownComponent)
	if err != nil {
		return nil, err
	}
	result = append(result, preSteps...)

	planStep, err := sg.installSignalStep(ctx, installID, fmt.Sprintf("sync and plan tear down %s", name), pgtype.Hstore{}, &componentteardownsyncandplan.Signal{
		InstallComponentID: installComponentID,
		InstallID:          installID,
		ComponentID:        componentID,
		Role:               flw.Role,
	}, flw.PlanOnly, WithSkippable(false))
	if err != nil {
		return nil, err
	}

	applyStep, err := sg.installSignalStep(ctx, installID, fmt.Sprintf("apply tear down %s", name), pgtype.Hstore{}, &componentteardownapplyplan.Signal{
		InstallComponentID: installComponentID,
		InstallID:          installID,
		ComponentID:        componentID,
	}, flw.PlanOnly)
	if err != nil {
		return nil, err
	}

	if flw.PlanOnly {
		result = append(result, planStep)
	} else {
		result = append(result, planStep, applyStep)
	}

	postSteps, err := runbookComponentLifecycleSteps(ctx, lifecycle, component, app.ActionWorkflowTriggerTypePostTeardownComponent)
	if err != nil {
		return nil, err
	}
	result = append(result, postSteps...)

	return result, nil
}

func runbookActionStep(ctx workflow.Context, installID string, stepCfg *app.RunbookStepConfig, flw *app.Workflow, sg *stepGroup) (*app.WorkflowStep, error) {
	triggeredByID, _ := flw.TriggeredByID()

	sg.nextGroupNamed(fmt.Sprintf("action: %s", stepCfg.Name))

	if stepCfg.ActionWorkflowID.ValueString() != "" {
		targets, err := flw.ExecutionTargets()
		if err != nil {
			return nil, err
		}
		if targets != nil {
			target, ok := targets.Actions[stepCfg.ActionWorkflowID.ValueString()]
			if !ok {
				return nil, errors.New("missing prepared runbook action target")
			}
			sig := &executeactionworkflow.Signal{Signal: &actionworkflowrun.Signal{
				InstallID: installID, InstallActionWorkflowID: target.InstallActionWorkflowID,
				AppConfigID: targets.AppConfigID, ActionWorkflowConfigID: target.ConfigID,
				TriggerType: app.ActionWorkflowTriggerTypeManual, TriggeredByID: triggeredByID, TriggeredByType: "runbook",
				RunEnvVars: dbgenerics.ToStringMap(stepCfg.EnvVars),
			}}
			return sg.installSignalStep(ctx, installID, fmt.Sprintf("action: %s", stepCfg.Name), pgtype.Hstore{}, sig, false)
		}
		iaw, err := activities.AwaitGetInstallActionWorkflow(ctx, activities.GetInstallActionWorkflowRequest{
			InstallID:        installID,
			ActionWorkflowID: stepCfg.ActionWorkflowID.ValueString(),
		})
		if err != nil {
			return nil, errors.Wrap(err, "unable to get install action workflow")
		}

		sig := &executeactionworkflow.Signal{
			Signal: &actionworkflowrun.Signal{
				InstallID:               installID,
				InstallActionWorkflowID: iaw.ID,
				TriggerType:             app.ActionWorkflowTriggerTypeManual,
				TriggeredByID:           triggeredByID,
				TriggeredByType:         "runbook",
				RunEnvVars:              dbgenerics.ToStringMap(stepCfg.EnvVars),
			},
		}

		return sg.installSignalStep(ctx, installID, fmt.Sprintf("action: %s", stepCfg.Name), pgtype.Hstore{}, sig, false)
	}

	// Inline ad-hoc action: create the run record first, then reference by ID
	adHocRun, err := activities.AwaitCreateAdHocActionRunForRunbook(ctx, activities.CreateAdHocActionRunForRunbookRequest{
		InstallID:         installID,
		InstallWorkflowID: flw.ID,
		Command:           stepCfg.Command,
		InlineContents:    stepCfg.InlineContents,
		EnvVars:           stepCfg.EnvVars,
		Timeout:           stepCfg.Timeout,
		Role:              stepCfg.Role,
		TriggeredByID:     triggeredByID,
		TriggeredByType:   "runbook",
	})
	if err != nil {
		return nil, errors.Wrap(err, "unable to create ad-hoc action run for runbook")
	}

	sig := &executeactionworkflow.Signal{
		Signal: &actionworkflowrun.Signal{
			InstallID:        installID,
			AdhocActionRunID: adHocRun.ID,
			TriggerType:      app.ActionWorkflowTriggerTypeAdHoc,
			TriggeredByID:    triggeredByID,
			TriggeredByType:  "runbook",
			Role:             stepCfg.Role,
		},
	}

	return sg.installSignalStep(ctx, installID, fmt.Sprintf("action: %s", stepCfg.Name), pgtype.Hstore{}, sig, false)
}

func runbookSyncSecretsSteps(ctx workflow.Context, installID string, stepCfg *app.RunbookStepConfig, flw *app.Workflow, sg *stepGroup, lifecycle *genCtx) ([]*app.WorkflowStep, error) {
	role := stepCfg.Role
	if role == "" {
		role = flw.Role
	}

	runLifecycle := stepCfg.RunLifecycleActions && lifecycle != nil && !flw.PlanOnly
	result := make([]*app.WorkflowStep, 0, 1)
	if runLifecycle {
		preSteps, err := getLifecycleActionsSteps(ctx, lifecycle, app.ActionWorkflowTriggerTypePreSecretsSync)
		if err != nil {
			return nil, errors.Wrap(err, "unable to generate pre-secrets-sync actions")
		}
		result = append(result, preSteps...)
	}

	sg.nextGroupNamed(fmt.Sprintf("sync secrets: %s", stepCfg.Name))
	step, err := sg.installSignalStep(ctx, installID, fmt.Sprintf("sync secrets: %s", stepCfg.Name), pgtype.Hstore{}, &syncsecrets.Signal{
		InstallID: installID,
		Role:      role,
	}, flw.PlanOnly, WithSkippable(false))
	if err != nil {
		return nil, err
	}
	result = append(result, step)

	if !runLifecycle {
		return result, nil
	}
	postSteps, err := getLifecycleActionsSteps(ctx, lifecycle, app.ActionWorkflowTriggerTypePostSecretsSync)
	if err != nil {
		return nil, errors.Wrap(err, "unable to generate post-secrets-sync actions")
	}
	return append(result, postSteps...), nil
}

func runbookSandboxLifecycleSteps(ctx workflow.Context, installID string, stepCfg *app.RunbookStepConfig, flw *app.Workflow, sg *stepGroup, install *app.Install, lifecycle *genCtx) ([]*app.WorkflowStep, error) {
	sandbox, err := activities.AwaitGetInstallSandboxByInstallID(ctx, installID)
	if err != nil {
		return nil, errors.Wrap(err, "unable to get install sandbox")
	}
	targets, err := flw.ExecutionTargets()
	if err != nil {
		return nil, err
	}
	if targets != nil && (sandbox.ID != targets.InstallSandboxID || sandbox.OrgID != targets.OrgID || sandbox.InstallID != targets.InstallID) {
		return nil, errors.New("install sandbox changed after the runbook was requested")
	}

	role := stepCfg.Role
	if role == "" {
		role = flw.Role
	}

	var (
		planLabel   string
		applyLabel  string
		planSignal  signal.Signal
		applySignal signal.Signal
		preTrigger  app.ActionWorkflowTriggerType
		postTrigger app.ActionWorkflowTriggerType
	)
	switch stepCfg.Type {
	case app.RunbookStepTypeSandboxReprovision:
		planLabel = fmt.Sprintf("sandbox reprovision plan: %s", stepCfg.Name)
		applyLabel = fmt.Sprintf("sandbox reprovision apply: %s", stepCfg.Name)
		planSignal = &reprovisionsandboxplan.Signal{InstallSandboxID: sandbox.ID, InstallID: installID, Role: role}
		applySignal = &reprovisionsandboxapplyplan.Signal{InstallSandboxID: sandbox.ID, InstallID: installID}
		preTrigger, postTrigger = app.ActionWorkflowTriggerTypePreReprovisionSandbox, app.ActionWorkflowTriggerTypePostReprovisionSandbox
	case app.RunbookStepTypeSandboxDeprovision:
		planLabel = fmt.Sprintf("sandbox deprovision plan: %s", stepCfg.Name)
		applyLabel = fmt.Sprintf("sandbox deprovision apply: %s", stepCfg.Name)
		planSignal = &deprovisionsandboxplan.Signal{InstallSandboxID: sandbox.ID, InstallID: installID, Role: role}
		applySignal = &deprovisionsandboxapplyplan.Signal{InstallSandboxID: sandbox.ID, InstallID: installID}
		preTrigger, postTrigger = app.ActionWorkflowTriggerTypePreDeprovisionSandbox, app.ActionWorkflowTriggerTypePostDeprovisionSandbox
	default:
		return nil, errors.Errorf("unsupported sandbox lifecycle step type %q", stepCfg.Type)
	}

	runLifecycle := lifecycle != nil && !flw.PlanOnly
	result := make([]*app.WorkflowStep, 0, 2)
	if runLifecycle {
		preSteps, err := getLifecycleActionsSteps(ctx, lifecycle, preTrigger)
		if err != nil {
			return nil, errors.Wrapf(err, "unable to generate %s actions", preTrigger)
		}
		result = append(result, preSteps...)
	}

	sg.nextGroupNamed(fmt.Sprintf("sandbox %s: %s", strings.TrimPrefix(string(stepCfg.Type), "sandbox_"), stepCfg.Name))

	finish := func(steps []*app.WorkflowStep) ([]*app.WorkflowStep, error) {
		if !runLifecycle {
			return steps, nil
		}
		postSteps, err := getLifecycleActionsSteps(ctx, lifecycle, postTrigger)
		if err != nil {
			return nil, errors.Wrapf(err, "unable to generate %s actions", postTrigger)
		}
		return append(steps, postSteps...), nil
	}

	planStep, err := sg.installSignalStep(ctx, installID, planLabel, pgtype.Hstore{}, planSignal, flw.PlanOnly, WithSkippable(false))
	if err != nil {
		return nil, err
	}
	result = append(result, planStep)

	if flw.PlanOnly {
		return result, nil
	}

	applyStep, err := sg.installSignalStep(ctx, installID, applyLabel, pgtype.Hstore{}, applySignal, flw.PlanOnly, WithMaxAutoRetries(install.AppSandboxConfig.GetMaxAutoRetries()))
	if err != nil {
		return nil, err
	}
	result = append(result, applyStep)

	// Optionally redeploy all components after a sandbox (re)provision, mirroring the standalone workflows.
	// Deprovision never deploys; SkipComponentDeploys lets the runbook author opt out.
	if stepCfg.SkipComponentDeploys || stepCfg.Type == app.RunbookStepTypeSandboxDeprovision {
		return finish(result)
	}

	appCfg, err := activities.AwaitGetAppConfigByID(ctx, install.AppConfigID)
	if err != nil {
		return nil, errors.Wrap(err, "unable to get app config")
	}
	awData, err := activities.AwaitGetActionWorkflows(ctx, &activities.GetActionWorkflows{InstallID: installID})
	if err != nil {
		return nil, errors.Wrap(err, "unable to get action workflows")
	}
	if targets != nil {
		if err := hydrateRunbookComponentTargets(appCfg, targets); err != nil {
			return nil, err
		}
	}
	awData, err = selectRunbookActionWorkflows(awData, targets)
	if err != nil {
		return nil, err
	}

	dg := newGenCtx(sg, flw, installID, appCfg, awData, WithInstallInputs(install.CurrentInstallInputs))
	deploySteps, err := deployAllComponents(ctx, dg, true)
	if err != nil {
		return nil, errors.Wrap(err, "unable to generate component deploy steps")
	}
	result = append(result, deploySteps...)

	return finish(result)
}

func runbookActionWorkflows(ctx workflow.Context, installID string, targets *app.InstallExecutionTargets) ([]*app.InstallActionWorkflow, error) {
	awData, err := activities.AwaitGetActionWorkflows(ctx, &activities.GetActionWorkflows{InstallID: installID})
	if err != nil {
		return nil, errors.Wrap(err, "unable to get action workflows")
	}
	return selectRunbookActionWorkflows(awData, targets)
}

func selectRunbookActionWorkflows(awData []*app.InstallActionWorkflow, targets *app.InstallExecutionTargets) ([]*app.InstallActionWorkflow, error) {
	if targets == nil {
		return awData, nil
	}
	selected := make([]*app.InstallActionWorkflow, 0, len(targets.Actions))
	for _, action := range awData {
		if target, ok := targets.Actions[action.ActionWorkflowID]; ok && target.InstallActionWorkflowID == action.ID {
			selected = append(selected, action)
		}
	}
	if len(selected) != len(targets.Actions) {
		return nil, errors.New("prepared runbook action is no longer installed")
	}
	return selected, nil
}

func hydrateRunbookComponentTargets(cfg *app.AppConfig, targets *app.InstallExecutionTargets) error {
	if cfg.ID != targets.AppConfigID || cfg.AppID != targets.AppID || cfg.OrgID != targets.OrgID || len(cfg.ComponentConfigConnections) != len(targets.Components) {
		return errors.New("app config does not match prepared runbook targets")
	}
	for i := range cfg.ComponentConfigConnections {
		ccc := &cfg.ComponentConfigConnections[i]
		target, ok := targets.Components[ccc.ComponentID]
		if !ok || target.ConfigID != ccc.ID || ccc.OrgID != targets.OrgID || ccc.Component.OrgID != targets.OrgID || ccc.Component.AppID != targets.AppID {
			return errors.New("component does not match prepared runbook target")
		}
		ccc.Component.Name = target.Name
		ccc.Component.Type = ccc.Type
	}
	for id, target := range targets.Actions {
		found := false
		for _, action := range cfg.ActionWorkflowConfigs {
			if action.ActionWorkflowID == id && action.ID == target.ConfigID && action.AppConfigID == targets.AppConfigID && action.AppID == targets.AppID && action.OrgID == targets.OrgID {
				found = true
				break
			}
		}
		if !found {
			return errors.New("action config does not match prepared execution target")
		}
	}
	return nil
}

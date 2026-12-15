package v2

import (
	"slices"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pkg/errors"
	"go.temporal.io/sdk/workflow"

	"github.com/nuonco/nuon/pkg/generics"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/installs/helpers/syncstatus"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/installs/signals/awaitrunnerhealthy"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/installs/worker/activities"
)

func Reconcile(ctx workflow.Context, flw *app.Workflow) (*app.GenerateStepsResult, error) {
	installID := generics.FromPtrStr(flw.Metadata["install_id"])
	if flw.Request == nil || flw.Request.Reconcile == nil {
		return nil, errors.New("reconcile workflow has no reconcile target")
	}
	target := flw.Request.Reconcile

	install, err := activities.AwaitGetByInstallID(ctx, installID)
	if err != nil {
		return nil, errors.Wrap(err, "unable to get install")
	}

	pinnedAppConfigID := install.AppConfigID
	if flw.Request.PinnedAppConfigID != "" {
		pinnedAppConfigID = flw.Request.PinnedAppConfigID
	}

	pinnedInputs := install.CurrentInstallInputs
	if target.InputsID == "" {
		pinnedInputs = nil
	} else if pinnedInputs == nil || pinnedInputs.ID != target.InputsID {
		loaded, loadErr := activities.AwaitGetInstallInputsState(ctx, activities.GetInstallInputsStateRequest{
			InstallID: installID,
			InputsID:  target.InputsID,
		})
		if loadErr != nil {
			return nil, errors.Wrap(loadErr, "unable to get pinned install inputs")
		}
		pinnedInputs = loaded
	}

	baseGroup, cursor := 0, -1
	for _, step := range flw.Steps {
		baseGroup = max(baseGroup, step.GroupIdx)
		if id := generics.FromPtrStr(step.Metadata[syncstatus.ReconcileResourceStepMetadataKey]); id != "" {
			cursor = max(cursor, slices.Index(target.ResourceIDs, id))
		}
	}

	if len(flw.Steps) == 0 {
		sg := newStepGroup(flw)
		sg.nextGroupEager()
		step, err := sg.installSignalStep(ctx, installID, runnerHealthyStepName, pgtype.Hstore{}, &awaitrunnerhealthy.Signal{
			InstallID: installID,
			Mode:      awaitrunnerhealthy.ModeRequireActive,
		}, flw.PlanOnly)
		if err != nil {
			return nil, err
		}
		return sg.Result([]*app.WorkflowStep{step}), nil
	}

	states, err := activities.AwaitGetReconcileResources(ctx, activities.GetReconcileResourcesRequest{InstallID: installID, AppConfigID: pinnedAppConfigID, InputsID: target.InputsID})
	if err != nil {
		return nil, errors.Wrap(err, "unable to get resource sync status")
	}
	appCfg, err := activities.AwaitGetAppConfigByID(ctx, pinnedAppConfigID)
	if err != nil {
		return nil, errors.Wrap(err, "unable to get app config")
	}
	awData, err := activities.AwaitGetActionWorkflows(ctx, &activities.GetActionWorkflows{InstallID: installID})
	if err != nil {
		return nil, errors.Wrap(err, "unable to get action workflows")
	}
	dg := newGenCtx(newStepGroup(flw), flw, installID, appCfg, awData, WithInstallInputs(pinnedInputs))

	for _, id := range target.ResourceIDs[cursor+1:] {
		state := states[id]
		if state == nil || !state.NeedsReconcile {
			continue
		}
		dg.sg = newStepGroup(flw)
		dg.sg.idx = baseGroup
		var steps []*app.WorkflowStep
		switch syncstatus.InstallResourceSyncStatusResourceKind(state.Kind) {
		case syncstatus.InstallResourceSyncStatusResourceKindSandbox:
			steps, err = getSandboxReprovisionSteps(ctx, dg, install, false)
		default:
			steps, err = getComponentDeploySteps(ctx, dg, []string{state.ComponentID})
		}
		if err != nil {
			return nil, err
		}
		if len(steps) == 0 {
			continue
		}
		for _, step := range steps {
			if step.Metadata == nil {
				step.Metadata = pgtype.Hstore{}
			}
			step.Metadata[syncstatus.ReconcileResourceStepMetadataKey] = generics.ToPtr(id)
		}
		return dg.sg.Result(steps), nil
	}
	return &app.GenerateStepsResult{}, nil
}

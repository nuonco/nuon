package v2

import (
	"github.com/nuonco/nuon/pkg/config/refs"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/appconfiggraph"
	"go.temporal.io/sdk/workflow"
)

func componentDeployLayers(dg *genCtx, ids []string) ([][]string, error) {
	graph := appconfiggraph.NewGraph(dg.cccByComp)
	byName := make(map[string]string, len(dg.cccByComp))
	for id, ccc := range dg.cccByComp {
		byName[ccc.Component.Name] = id
	}
	for _, id := range ids {
		deps := graph.DepEdges()[id]
		if deps == nil {
			continue
		}
		for _, cfg := range dg.appCfg.ActionWorkflowConfigs {
			if !cfg.HasComponentTrigger(app.ActionWorkflowTriggerTypePreDeployComponent, id) &&
				!cfg.HasComponentTrigger(app.ActionWorkflowTriggerTypePostDeployComponent, id) {
				continue
			}
			for _, dep := range cfg.ComponentDependencyIDs {
				if dep != id {
					deps[dep] = struct{}{}
				}
			}
			for _, ref := range cfg.Refs {
				if dep := byName[ref.Name]; ref.Type == refs.RefTypeComponents && dep != "" && dep != id {
					deps[dep] = struct{}{}
				}
			}
		}
	}
	return graph.Layers(ids)
}

func layerHasComponentActions(dg *genCtx, ids []string) bool {
	for _, id := range ids {
		for _, typ := range []app.ActionWorkflowTriggerType{
			app.ActionWorkflowTriggerTypePreDeployComponent,
			app.ActionWorkflowTriggerTypePostDeployComponent,
		} {
			if len(filterActionWorkflowsByTrigger(dg.awData, typ, id, dg.appCfg)) > 0 {
				return true
			}
		}
	}
	return false
}

func getComponentWaveDeploySteps(ctx workflow.Context, dg *genCtx, ids []string) ([]*app.WorkflowStep, error) {
	layers, err := componentDeployLayers(dg, ids)
	if err != nil {
		return nil, err
	}
	var steps []*app.WorkflowStep
	for depth, layer := range layers {
		positions := make(map[string]int, len(layer))
		for i, id := range layer {
			positions[id] = i
		}
		for i, id := range layer {
			comp, ok := dg.components[id]
			if !ok || !dg.effectiveEnabled(id) {
				continue
			}
			if !comp.Type.IsImage() {
				prereqs, err := getImageDepSyncSteps(ctx, dg, id, i, positions)
				if err != nil {
					return nil, err
				}
				steps = append(steps, prereqs...)
			}
			prereqs, err := getComponentActionImageDepSyncSteps(ctx, dg, &comp,
				app.ActionWorkflowTriggerTypePreDeployComponent, app.ActionWorkflowTriggerTypePostDeployComponent)
			if err != nil {
				return nil, err
			}
			steps = append(steps, prereqs...)
		}
		dg.deployWave = depth + 1
		if layerHasComponentActions(dg, layer) {
			dg.deployWave = 0
		}
		deploySteps, err := getComponentDeploySteps(ctx, dg, layer)
		dg.deployWave = 0
		if err != nil {
			return nil, err
		}
		steps = append(steps, deploySteps...)
		for _, id := range layer {
			if comp := dg.components[id]; comp.Type.IsImage() && dg.effectiveEnabled(id) {
				dg.addedImageDepSyncs[id] = struct{}{}
			}
		}
	}
	return steps, nil
}

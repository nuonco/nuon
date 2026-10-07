package v2

import (
	"slices"

	"github.com/nuonco/nuon/pkg/config/refs"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/appconfiggraph"
	"go.temporal.io/sdk/workflow"
)

type componentDeployDAG struct {
	graph    *appconfiggraph.Graph
	groupIdx map[string]int
}

func componentDeployGraph(dg *genCtx) *appconfiggraph.Graph {
	graph := appconfiggraph.NewGraph(dg.cccByComp)
	byName := make(map[string]string, len(dg.cccByComp))
	for id, ccc := range dg.cccByComp {
		byName[ccc.Component.Name] = id
	}
	installed := make(map[string]bool, len(dg.awData))
	for _, action := range dg.awData {
		installed[action.ActionWorkflowID] = true
	}
	for _, cfg := range dg.appCfg.ActionWorkflowConfigs {
		if !installed[cfg.ActionWorkflowID] {
			continue
		}
		for _, trigger := range cfg.Triggers {
			if trigger.Type != app.ActionWorkflowTriggerTypePreDeployComponent && trigger.Type != app.ActionWorkflowTriggerTypePostDeployComponent {
				continue
			}
			id := trigger.ComponentID.ValueString()
			deps := graph.DepEdges()[id]
			if deps == nil || unsupportedComponentType(dg.components[id]) {
				continue
			}
			for _, dep := range cfg.ComponentDependencyIDs {
				if dep != id {
					deps[dep] = struct{}{}
				}
			}
			for _, ref := range slices.Concat(cfg.Refs, refs.ParseFieldRefs(cfg.Image)) {
				if dep := byName[ref.Name]; ref.Type == refs.RefTypeComponents && dep != "" && dep != id {
					deps[dep] = struct{}{}
				}
			}
		}
	}
	return graph
}

func (dg *genCtx) nextDeployGroup(id string) {
	dg.sg.nextGroup()
	dag := dg.deployDAG
	if dag == nil {
		return
	}
	g := dg.sg.currentGroup
	g.DependsOn = []int{}
	for dep := range dag.graph.DepEdges()[id] {
		if idx, ok := dag.groupIdx[dep]; ok {
			g.DependsOn = append(g.DependsOn, idx)
		}
	}
	if syncIdx, ok := dag.groupIdx[id]; ok {
		g.DependsOn = append(g.DependsOn, syncIdx)
	}
	slices.Sort(g.DependsOn)
	dag.groupIdx[id] = g.GroupIdx
}

func getComponentDAGDeploySteps(ctx workflow.Context, dg *genCtx, ids []string) ([]*app.WorkflowStep, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	graph := componentDeployGraph(dg)
	layers, err := graph.Layers(ids)
	if err != nil {
		return nil, err
	}
	dg.deployDAG = &componentDeployDAG{graph: graph, groupIdx: make(map[string]int, len(ids))}
	defer func() { dg.deployDAG = nil }()
	return getComponentDeploySteps(ctx, dg, slices.Concat(layers...))
}

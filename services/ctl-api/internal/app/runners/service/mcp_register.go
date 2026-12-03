package service

import (
	"github.com/modelcontextprotocol/go-sdk/mcp"

	apiPkg "github.com/nuonco/nuon/services/ctl-api/internal/pkg/api"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/require"
)

func (s *service) RegisterMCPTools(server *mcp.Server) {
	require.MCPTool(server, apiPkg.MCPReadTool(
		"get_workflow_step_logs",
		"Get workflow step logs",
		"Get logs for a workflow step. Resolves the step's target (deploy, sandbox run, or action run) "+
			"to its log stream and returns log records from ClickHouse. Returns newest logs first by default. "+
			"Use the cursor for pagination when has_more is true. "+
			"If the step has no log stream yet, logs is empty and message says so. That is not a workflow failure.",
	), require.MCPResolve(require.RequirementDescription{Kind: "dynamic", Operations: []permissions.OperationID{permissions.WorkflowInspect}, Conditional: []require.ConditionalOperation{
		{Operation: permissions.LogStreamRead, When: "the workflow step has a linked log stream"},
	}}, s.stepLogsAccess), s.mcpGetWorkflowStepLogs)

	ownerLogMCPTool(s, server, apiPkg.MCPReadTool(
		"get_deploy_logs",
		"Get deploy logs",
		"Get logs for an install deploy by deploy_id. Returns log records from ClickHouse, newest first. "+
			"Use the cursor for pagination when has_more is true.",
	), "install_deploys", func(in mcpGetDeployLogsInput) string { return in.DeployID }, s.mcpGetDeployLogs)

	ownerLogMCPTool(s, server, apiPkg.MCPReadTool(
		"get_build_logs",
		"Get build logs",
		"Get logs for a component build by build_id. Returns log records from ClickHouse, newest first. "+
			"Use the cursor for pagination when has_more is true.",
	), "component_builds", func(in mcpGetBuildLogsInput) string { return in.BuildID }, s.mcpGetBuildLogs)
}

package controlplane

import (
	"net/url"
	"strings"
)

// Runner API routes an isolated build executor uses to run one control-plane
// job. Every route is authenticated with that job's own token.
const (
	RoutePrefix              = "/v1/control-plane-jobs"
	RouteJob                 = RoutePrefix + "/:job_id"
	RoutePlan                = RouteJob + "/plan"
	RouteCompositePlan       = RouteJob + "/composite-plan"
	RouteRegistryCredentials = RouteJob + "/registry-credentials"
	RouteExecution           = RouteJob + "/executions/:execution_id"
	RouteExecutionResult     = RouteExecution + "/result"
	RouteExecutionOutputs    = RouteExecution + "/outputs"
	RouteLogs                = RouteJob + "/logs"
	RouteTraces              = RouteJob + "/traces"
)

type PlanJSONResponse struct {
	PlanJSON string `json:"plan_json"`
}

type WriteLogsRequest struct {
	Records []OTELLogRecord `json:"records"`
}

type WriteTracesRequest struct {
	Records []OTELTraceRecord `json:"records"`
}

func RoutePath(route, jobID, executionID string) string {
	return strings.NewReplacer(
		":job_id", url.PathEscape(jobID),
		":execution_id", url.PathEscape(executionID),
	).Replace(route)
}

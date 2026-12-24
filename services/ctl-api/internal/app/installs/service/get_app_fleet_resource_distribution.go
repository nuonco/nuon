package service

import (
	"fmt"
	"net/http"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/installs/helpers"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/installs/helpers/syncstatus"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
)

type AppFleetResourceDistribution struct {
	TotalInstalls int64                             `json:"total_installs"`
	Resources     []AppFleetResource                `json:"resources"`
	Runs          map[string]*InstallOverviewCommit `json:"runs"`
}

type AppFleetResource struct {
	Type           string                `json:"type"`
	ComponentID    string                `json:"component_id,omitempty"`
	Name           string                `json:"name"`
	Total          int64                 `json:"total"`
	Unknown        int64                 `json:"unknown"`
	Unlinked       int64                 `json:"unlinked"`
	DistinctRuns   int                   `json:"distinct_runs"`
	Runs           []AppFleetResourceRun `json:"runs"`
	RemainingCount int64                 `json:"remaining_count"`
}

type AppFleetResourceRun struct {
	RunID       string `json:"run_id"`
	AppConfigID string `json:"app_config_id"`
	Count       int64  `json:"count"`
}

// @ID GetAppFleetResourceDistribution
// @Summary Applied run distribution by resource in one install group
// @Description Counts each resource once per matching install. Runs sharing an applied config share a bucket labeled by the newest tracking run. Returns the five largest buckets per resource, or all buckets when resource_type is set. Unknown means no applied config; unlinked means no matching tracked branch run.
// @Param app_id path string true "app ID"
// @Param app_branch_id query string true "branch ID"
// @Param app_branch_group query string true "install group name; __none__ for ungrouped installs"
// @Param resource_type query string false "component, sandbox or stack"
// @Param component_id query string false "required for resource_type=component"
// @Param q query string false "search by install name or ID"
// @Param labels query string false "label filter (key:value,key:value)"
// @Param health query string false "comma-separated health states"
// @Param runner_status query string false "active or not-active"
// @Param rollout query string false "applied, behind or unknown"
// @Tags apps
// @Produce json
// @Security APIKey
// @Security OrgID
// @Success 200 {object} service.AppFleetResourceDistribution
// @Failure 400,401,403,404,500 {object} stderr.ErrResponse
// @Router /v1/apps/{app_id}/fleet/resource-distribution [GET]
func (s *service) GetAppFleetResourceDistribution(ctx *gin.Context) {
	org, err := cctx.OrgFromContext(ctx)
	if err != nil {
		ctx.Error(err)
		return
	}
	current, err := s.findAppByNameOrID(ctx, org.ID, ctx.Param("app_id"))
	if err != nil {
		ctx.Error(err)
		return
	}
	f, err := parseFleetFilters(ctx)
	if err != nil {
		ctx.Error(err)
		return
	}
	if err := f.parseResource(ctx, true); err != nil {
		ctx.Error(err)
		return
	}
	out := AppFleetResourceDistribution{Resources: []AppFleetResource{}, Runs: map[string]*InstallOverviewCommit{}}
	err = s.fleetTx(ctx, func(tx *gorm.DB) error {
		if err := f.loadInstallIDs(ctx, tx, org.ID, current.ID); err != nil {
			return err
		}
		scoped, args, err := fleetScopedSQL(fleetViewName(tx), org.ID, current.ID, f)
		if err != nil {
			return err
		}
		return out.load(tx, org.ID, f, scoped, args)
	})
	if err != nil {
		ctx.Error(fmt.Errorf("unable to load fleet distribution: %w", err))
		return
	}
	ctx.JSON(http.StatusOK, out)
}

func (f *fleetFilters) parseResource(ctx *gin.Context, distribution bool) error {
	f.resourceType = ctx.Query("resource_type")
	f.appliedRunID = ctx.Query("applied_run_id")
	f.excludeRunID = ctx.Query("exclude_applied_run_id")
	hasRun := f.appliedRunID != "" || f.excludeRunID != ""
	if !distribution && !hasRun && f.resourceType == "" {
		return nil
	}
	var message string
	switch {
	case f.branchID == nil || *f.branchID == fleetNoneToken || f.group == nil:
		message = "app_branch_id and app_branch_group are required for resource distribution"
	case distribution && hasRun:
		message = "use fleet/installs to filter by applied run"
	case !distribution && (!hasRun || f.appliedRunID != "" && f.excludeRunID != ""):
		message = "specify exactly one of applied_run_id and exclude_applied_run_id"
	case f.resourceType != "component" && f.resourceType != "sandbox" && f.resourceType != "stack" && !(distribution && f.resourceType == ""):
		message = "resource_type must be component, sandbox or stack"
	case (f.resourceType == "component") != (f.componentID != ""):
		message = "component_id and resource_type=component must be specified together"
	default:
		return nil
	}
	return stderr.ErrUser{Err: fmt.Errorf("invalid resource filter: %s", message), Description: message}
}

const fleetComponentsSQL = `SELECT f.*, 'component' AS type, c.id AS component_id, c.name AS resource_name,
       NULLIF(ic.app_config_ref->>'applied_config_id', '') AS config_id
FROM scope f
JOIN LATERAL (
    SELECT component_id, live.app_config_ref
    FROM (SELECT DISTINCT component_id FROM component_config_connections
          WHERE app_config_id = f.app_config_id AND deleted_at = 0) desired
    FULL JOIN (SELECT component_id, app_config_ref FROM install_components
               WHERE install_id = f.id AND deleted_at = 0) live USING (component_id)
) ic ON true
JOIN components c ON c.id = ic.component_id AND c.app_id = f.app_id AND c.deleted_at = 0`

const fleetSandboxSQL = `(SELECT DISTINCT ON (f.id) f.*, 'sandbox' AS type, '' AS component_id, 'Sandbox' AS resource_name,
       NULLIF(sb.app_config_ref->>'applied_config_id', '') AS config_id
FROM scope f LEFT JOIN install_sandboxes sb ON sb.install_id = f.id AND sb.deleted_at = 0
WHERE sb.id IS NOT NULL OR EXISTS (SELECT 1 FROM app_sandbox_configs WHERE app_config_id = f.app_config_id AND deleted_at = 0)
ORDER BY f.id, sb.created_at DESC, sb.id DESC)`

const fleetStackSQL = `(SELECT DISTINCT ON (f.id) f.*, 'stack' AS type, '' AS component_id, 'Stack' AS resource_name,
       NULLIF(st.app_config_ref->>'applied_config_id', '') AS config_id
FROM scope f LEFT JOIN install_stacks st ON st.install_id = f.id AND st.deleted_at = 0
WHERE st.id IS NOT NULL OR EXISTS (SELECT 1 FROM app_stack_configs WHERE app_config_id = f.app_config_id AND deleted_at = 0)
ORDER BY f.id, st.created_at DESC, st.id DESC)`

func (f fleetFilters) resourceSQL(scoped string, args []any) (string, []any) {
	var resources string
	switch f.resourceType {
	case "component":
		resources = `SELECT f.*, 'component' AS type, c.id AS component_id, c.name AS resource_name,
       NULLIF(ic.app_config_ref->>'applied_config_id', '') AS config_id
FROM scope f JOIN components c ON c.app_id = f.app_id AND c.id = ? AND c.deleted_at = 0
LEFT JOIN LATERAL (
    SELECT component_id, app_config_ref FROM install_components
    WHERE install_id = f.id AND component_id = c.id AND deleted_at = 0
    LIMIT 1
) ic ON true
WHERE ic.component_id IS NOT NULL OR EXISTS (
    SELECT 1 FROM component_config_connections
    WHERE app_config_id = f.app_config_id AND component_id = c.id AND deleted_at = 0
)`
		args = append(args, f.componentID)
	case "stack":
		resources = fleetStackSQL
	case "sandbox":
		resources = fleetSandboxSQL
	default:
		resources = fleetComponentsSQL + " UNION ALL " + fleetSandboxSQL + " UNION ALL " + fleetStackSQL
	}
	return `WITH scope AS (` + scoped + `), resources AS (` + resources + `) `, args
}

func (f fleetFilters) matchResource(tx *gorm.DB, orgID, scoped string, args []any) (string, []any) {
	sql, args := f.resourceSQL(scoped, args)
	sql += `SELECT r.* FROM resources r WHERE `
	runs := helpers.InstallTrackingRuns(tx, orgID, *f.branchID).Select("app_config_id")
	switch f.appliedRunID {
	case "__unknown__":
		return sql + `r.config_id IS NULL`, args
	case "__unlinked__":
		return sql + `r.config_id IS NOT NULL AND r.config_id NOT IN (?)`, append(args, runs.Where("app_branch_runs.app_config_id IS NOT NULL"))
	case "":
		return sql + `r.config_id <> (?)`, append(args, runs.Where(app.AppBranchRun{ID: f.excludeRunID}))
	default:
		return sql + `r.config_id = (?)`, append(args, runs.Where(app.AppBranchRun{ID: f.appliedRunID}))
	}
}

func (out *AppFleetResourceDistribution) load(tx *gorm.DB, orgID string, f fleetFilters, scoped string, args []any) error {
	sql, args := f.resourceSQL(`SELECT id, app_id, app_config_id FROM (`+scoped+`) fleet`, args)
	tracked := helpers.InstallTrackingRuns(tx, orgID, *f.branchID).
		Select("DISTINCT ON (app_config_id) app_config_id, id").
		Where("app_config_id IN (SELECT DISTINCT config_id FROM buckets)").
		Order("app_config_id, created_at DESC, id DESC")
	sql += `, buckets AS (
    SELECT type, component_id, resource_name, config_id, count(*) AS count
    FROM resources GROUP BY config_id, component_id, type, resource_name
), ranked AS (
    SELECT b.*, run.id AS run_id,
           sum(count) OVER resource AS total,
           sum(count) FILTER (WHERE config_id IS NULL) OVER resource AS unknown,
           sum(count) FILTER (WHERE config_id IS NOT NULL AND run.id IS NULL) OVER resource AS unlinked,
           count(run.id) OVER resource AS distinct_runs,
           row_number() OVER (resource ORDER BY run.id IS NULL, count DESC, config_id) AS rank
    FROM buckets b LEFT JOIN (?) run ON run.app_config_id = b.config_id
    WINDOW resource AS (PARTITION BY type, component_id)
)
SELECT totals.total_installs, r.* FROM (SELECT count(*) AS total_installs FROM scope) totals
LEFT JOIN ranked r ON (r.rank = 1 OR r.run_id IS NOT NULL)`
	args = append(args, tracked)
	if f.resourceType == "" {
		sql += ` AND r.rank <= 5`
	}
	sql += ` ORDER BY r.type, r.component_id, r.rank`
	var rows []struct {
		TotalInstalls, Total, Unknown, Unlinked, Count   int64
		DistinctRuns                                     int
		Type, ComponentID, ResourceName, ConfigID, RunID string
	}
	if err := tx.Raw(sql, args...).Scan(&rows).Error; err != nil {
		return err
	}
	var ids []string
	var resource *AppFleetResource
	for _, row := range rows {
		out.TotalInstalls = row.TotalInstalls
		if row.Type == "" {
			continue
		}
		if resource == nil || resource.Type != row.Type || resource.ComponentID != row.ComponentID {
			out.Resources = append(out.Resources, AppFleetResource{
				Type: row.Type, ComponentID: row.ComponentID, Name: row.ResourceName,
				Total: row.Total, Unknown: row.Unknown, Unlinked: row.Unlinked,
				DistinctRuns: row.DistinctRuns, RemainingCount: row.Total - row.Unknown - row.Unlinked,
				Runs: []AppFleetResourceRun{},
			})
			resource = &out.Resources[len(out.Resources)-1]
		}
		if row.RunID == "" {
			continue
		}
		resource.RemainingCount -= row.Count
		resource.Runs = append(resource.Runs, AppFleetResourceRun{RunID: row.RunID, AppConfigID: row.ConfigID, Count: row.Count})
		if _, ok := out.Runs[row.RunID]; !ok {
			ids = append(ids, row.RunID)
			out.Runs[row.RunID] = nil
		}
	}
	if len(ids) == 0 {
		return nil
	}
	var runs []app.AppBranchRun
	if err := tx.Where(app.AppBranchRun{OrgID: orgID, AppBranchID: *f.branchID}).Where("id IN ?", ids).Preload("VCSConnectionCommit").Find(&runs).Error; err != nil {
		return err
	}
	for i := range runs {
		out.Runs[runs[i].ID] = syncstatus.CommitFromRun(&runs[i])
	}
	return nil
}

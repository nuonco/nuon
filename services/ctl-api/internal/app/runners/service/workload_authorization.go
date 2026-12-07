package service

import (
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/ownership"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/require"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
)

func (s *service) runnerChildMatches(ctx *gin.Context, orgID, runnerID string) error {
	processID := ctx.Param("process_id")
	if processID == "" {
		return nil
	}
	var process app.RunnerProcess
	if err := s.db.WithContext(ctx.Request.Context()).Select("id").
		Where(app.RunnerProcess{ID: processID, OrgID: orgID, RunnerID: runnerID}).Take(&process).Error; err != nil {
		return err
	}
	if shutdownID := ctx.Param("shutdown_id"); shutdownID != "" {
		var shutdown app.RunnerProcessShutdown
		return s.db.WithContext(ctx.Request.Context()).Select("id").
			Where(app.RunnerProcessShutdown{ID: shutdownID, OrgID: orgID, RunnerProcessID: processID}).Take(&shutdown).Error
	}
	return nil
}

func (s *service) helmRoute(router gin.IRouter, operation permissions.OperationID) *gin.RouterGroup {
	return require.NativeRoute(router, require.Point(operation, func(ctx *gin.Context) (permissions.Target, error) {
		orgID, err := cctx.OrgIDFromContext(ctx)
		if err != nil {
			return permissions.Target{}, err
		}
		return ownership.Target(ownership.Records(ctx.Request.Context(), s.db, orgID, &app.HelmChart{}), permissions.KindOperation, ctx.Param("helm_chart_id"))
	}))
}

func (s *service) executionInstallRoute(router gin.IRouter) *gin.RouterGroup {
	return require.NativeRoute(router, require.Point(permissions.ExecutionConfigRead, func(ctx *gin.Context) (permissions.Target, error) {
		orgID, err := cctx.OrgIDFromContext(ctx)
		if err != nil {
			return permissions.Target{}, err
		}
		var component app.InstallComponent
		if err := s.db.WithContext(ctx.Request.Context()).Where(app.InstallComponent{
			OrgID: orgID, InstallID: ctx.Param("install_id"), ComponentID: ctx.Param("component_id"),
		}, "OrgID", "InstallID", "ComponentID").Take(&component).Error; err != nil {
			return permissions.Target{}, err
		}
		return ownership.Target(ownership.Owner(ctx.Request.Context(), s.db, orgID, "install_components"), permissions.KindOperation, component.ID)
	}))
}

// Protocol job access follows the current assignment. The job's resource owner
// supplies app/install ancestry; its assigned runner supplies protocol authority.
func (s *service) workloadJobRoute(router gin.IRouter, operation permissions.OperationID) *gin.RouterGroup {
	return require.NativeRoute(router, require.Point(operation, func(ctx *gin.Context) (permissions.Target, error) {
		orgID, err := cctx.OrgIDFromContext(ctx)
		if err != nil {
			return permissions.Target{}, err
		}
		id := ctx.Param("runner_job_id")
		if id == "" {
			id = ctx.Param("job_id")
		}
		var job app.RunnerJob
		if err := s.db.WithContext(ctx.Request.Context()).Select("id", "org_id", "runner_id").
			Where(app.RunnerJob{ID: id, OrgID: orgID}, "ID", "OrgID").Take(&job).Error; err != nil {
			return permissions.Target{}, err
		}
		if runnerID := ctx.Param("runner_id"); runnerID != "" && runnerID != job.RunnerID {
			return permissions.Target{}, gorm.ErrRecordNotFound
		}
		var runner app.Runner
		if err := s.db.WithContext(ctx.Request.Context()).Select("id").
			Where(app.Runner{ID: job.RunnerID, OrgID: orgID}, "ID", "OrgID").Take(&runner).Error; err != nil {
			return permissions.Target{}, err
		}
		if executionID := ctx.Param("runner_job_execution_id"); executionID != "" {
			var execution app.RunnerJobExecution
			if err := s.db.WithContext(ctx.Request.Context()).Select("id").
				Where(app.RunnerJobExecution{ID: executionID, RunnerJobID: job.ID, OrgID: orgID}).Take(&execution).Error; err != nil {
				return permissions.Target{}, err
			}
		}
		target, err := ownership.Target(ownership.Records(ctx.Request.Context(), s.db, orgID, &app.RunnerJob{}), permissions.KindRunnerJob, job.ID)
		if err != nil {
			return permissions.Target{}, err
		}
		target.RelatedRunners = []permissions.Scope{{Kind: permissions.KindRunner, OrgID: orgID, ID: runner.ID}}
		return target, nil
	}))
}

func (s *service) runnerTelemetryRoute(router gin.IRouter) *gin.RouterGroup {
	return require.NativeRoute(router, require.Point(permissions.RunnerTelemetryTokenCreate, func(ctx *gin.Context) (permissions.Target, error) {
		acct, err := cctx.AccountFromGinContext(ctx)
		if err != nil {
			return permissions.Target{}, err
		}
		principal, err := s.resolveTelemetryRunnerPrincipal(ctx.Request.Context(), acct)
		if err != nil {
			return permissions.Target{}, err
		}
		return permissions.Target{ResolvedTarget: permissions.ResolvedTarget{
			Scope: permissions.Scope{Kind: permissions.KindRunner, OrgID: principal.OrgID, ID: acct.Subject},
		}}, nil
	}))
}

func (s *service) workloadLogRoute(router gin.IRouter) *gin.RouterGroup {
	return require.NativeRoute(router, require.Point(permissions.LogStreamAppend, func(ctx *gin.Context) (permissions.Target, error) {
		orgID, err := cctx.OrgIDFromContext(ctx)
		if err != nil {
			return permissions.Target{}, err
		}
		id := ctx.Param("log_stream_id")
		var stream struct {
			ID, OrgID, AppID, InstallID, OwnerID, OwnerType string
		}
		if err := ownership.Records(ctx.Request.Context(), s.db, orgID, &app.LogStream{}).
			Where("owned.id = ?", id).Take(&stream).Error; err != nil {
			return permissions.Target{}, err
		}
		target := permissions.Target{ResolvedTarget: permissions.ResolvedTarget{
			Scope: permissions.Scope{Kind: permissions.KindLogStream, OrgID: stream.OrgID, ID: stream.ID},
			AppID: stream.AppID, InstallID: stream.InstallID,
		}}
		var runnerIDs []string
		if err := s.db.WithContext(ctx.Request.Context()).Model(&app.RunnerJob{}).
			Where(app.RunnerJob{OrgID: orgID, LogStreamID: &id}).Where("runner_id IS NOT NULL").Pluck("runner_id", &runnerIDs).Error; err != nil {
			return permissions.Target{}, err
		}
		switch stream.OwnerType {
		case "runners", "runner_operations":
			runnerIDs = append(runnerIDs, stream.OwnerID)
		case "runner_processes":
			var processes []app.RunnerProcess
			query := s.db.WithContext(ctx.Request.Context()).Select("runner_id").Where(app.RunnerProcess{OrgID: orgID})
			if stream.OwnerID != "" {
				query = query.Where(app.RunnerProcess{ID: stream.OwnerID})
			} else {
				query = query.Where(app.RunnerProcess{LogStreamID: &id})
			}
			if err := query.Find(&processes).Error; err != nil {
				return permissions.Target{}, err
			}
			for _, process := range processes {
				runnerIDs = append(runnerIDs, process.RunnerID)
			}
		}
		var runners []app.Runner
		if err := s.db.WithContext(ctx.Request.Context()).Select("id").Where(app.Runner{OrgID: orgID}).
			Where("id IN ?", runnerIDs).Find(&runners).Error; err != nil {
			return permissions.Target{}, err
		}
		for _, runner := range runners {
			target.RelatedRunners = append(target.RelatedRunners, permissions.Scope{Kind: permissions.KindRunner, OrgID: orgID, ID: runner.ID})
		}
		return target, nil
	}))
}

package service

import (
	"fmt"

	"github.com/gin-gonic/gin"
	"github.com/go-playground/validator/v10"
	"go.uber.org/fx"
	"go.uber.org/zap"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/services/ctl-api/internal"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	installhelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/installs/helpers"
	notebookclient "github.com/nuonco/nuon/services/ctl-api/internal/app/notebooks/client"
	apiPkg "github.com/nuonco/nuon/services/ctl-api/internal/pkg/api"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/features"
	queueclient "github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/client"
)

type Params struct {
	fx.In

	V              *validator.Validate
	DB             *gorm.DB `name:"psql"`
	L              *zap.Logger
	Cfg            *internal.Config
	InstallHelpers *installhelpers.Helpers
	EndpointAudit  *apiPkg.EndpointAudit
	FeaturesClient *features.Features
	NotebookClient *notebookclient.Client
	QueueClient    *queueclient.Client
}

type service struct {
	apiPkg.RouteRegister
	v              *validator.Validate
	db             *gorm.DB
	l              *zap.Logger
	cfg            *internal.Config
	installHelpers *installhelpers.Helpers
	featuresClient *features.Features
	notebookClient *notebookclient.Client
	queueClient    *queueclient.Client
}

var _ apiPkg.Service = (*service)(nil)

func New(params Params) *service {
	return &service{
		RouteRegister: apiPkg.RouteRegister{
			EndpointAudit: params.EndpointAudit,
		},
		v:              params.V,
		db:             params.DB,
		l:              params.L,
		cfg:            params.Cfg,
		installHelpers: params.InstallHelpers,
		featuresClient: params.FeaturesClient,
		notebookClient: params.NotebookClient,
		queueClient:    params.QueueClient,
	}
}

func (s *service) RegisterPublicRoutes(api *gin.Engine) error {
	installs := api.Group("/v1/installs/:install_id")
	{
		notebooks := installs.Group("/notebooks")
		{
			s.installRoute(notebooks, permissions.NotebookCreate).POST("", s.CreateNotebook)
			s.installRoute(notebooks, permissions.NotebookInspect).GET("", s.GetNotebooks)
			s.installRoute(notebooks, permissions.NotebookInspect).GET("/:notebook_id", s.GetNotebook)
			s.installRoute(notebooks, permissions.NotebookUpdate).PATCH("/:notebook_id", s.UpdateNotebook)
			s.installRoute(notebooks, permissions.NotebookDelete).DELETE("/:notebook_id", s.DeleteNotebook)

			cells := notebooks.Group("/:notebook_id/cells")
			{
				s.installRoute(cells, permissions.NotebookUpdate).POST("", s.CreateCell)
				s.installRoute(cells, permissions.NotebookUpdate).PATCH("/:cell_id", s.UpdateCell)
				s.installRoute(cells, permissions.NotebookDelete).DELETE("/:cell_id", s.DeleteCell)
				s.installRoute(cells, permissions.NotebookUpdate).PUT("/reorder", s.ReorderCells)
				s.installRoute(cells, permissions.NotebookExecute).POST("/:cell_id/runs", s.RunCell)
				s.installRoute(cells, permissions.NotebookInspect).GET("/:cell_id/runs", s.GetCellRuns)
			}

			s.installRoute(notebooks, permissions.NotebookInspect).GET("/:notebook_id/runs/:run_id", s.GetCellRun)
		}
	}

	return nil
}

func (s *service) RegisterAuthRoutes(api *gin.Engine) error           { return nil }
func (s *service) RegisterInternalRoutes(api *gin.Engine) error       { return nil }
func (s *service) RegisterRunnerRoutes(api *gin.Engine) error         { return nil }
func (s *service) RegisterAdminDashboardRoutes(api *gin.Engine) error { return nil }
func (s *service) RegisterSlackRoutes(api *gin.Engine) error          { return nil }

// gate verifies the notebooks feature is enabled and resolves the org +
// install for the request. All notebook handlers begin with it.
func (s *service) gate(ctx *gin.Context) (*app.Org, *app.Install, error) {
	enabled, err := s.featuresClient.FeatureEnabled(ctx, app.OrgFeatureNotebooks)
	if err != nil || !enabled {
		return nil, nil, fmt.Errorf("notebooks feature is not enabled")
	}

	org, err := cctx.OrgFromContext(ctx)
	if err != nil {
		return nil, nil, err
	}

	var install app.Install
	if err := s.db.WithContext(ctx.Request.Context()).Where(&app.Install{ID: ctx.Param("install_id"), OrgID: org.ID}, "ID", "OrgID").Take(&install).Error; err != nil {
		return nil, nil, fmt.Errorf("install not found: %w", err)
	}

	return org, &install, nil
}

// getNotebook loads a notebook scoped to the org + install in the request.
func (s *service) getNotebook(ctx *gin.Context, orgID, installID, notebookID string) (*app.Notebook, error) {
	var nb app.Notebook
	res := s.db.WithContext(ctx).
		Where(app.Notebook{OrgID: orgID, InstallID: installID}).
		First(&nb, "id = ?", notebookID)
	if res.Error != nil {
		return nil, fmt.Errorf("unable to get notebook: %w", res.Error)
	}
	return &nb, nil
}

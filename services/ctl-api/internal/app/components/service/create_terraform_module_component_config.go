package service

import (
	"context"
	"fmt"
	"net/http"
	"slices"

	"github.com/Masterminds/semver/v3"
	"github.com/gin-gonic/gin"
	"github.com/go-playground/validator/v10"
	"github.com/pkg/errors"

	"github.com/nuonco/nuon/pkg/config"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/require"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/config/build"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/config/validation"
	validatorPkg "github.com/nuonco/nuon/services/ctl-api/internal/pkg/validator"
)

type CreateTerraformModuleComponentConfigRequest struct {
	basicVCSConfigRequest

	Version                      string             `json:"version"`
	Variables                    map[string]*string `json:"variables" validate:"required"`
	VariablesFiles               []string           `json:"variables_files,omitempty"`
	EnvVars                      map[string]*string `json:"env_vars" validate:"required"`
	BuildTimeout                 string             `json:"build_timeout,omitempty"`  // Duration string for build operations (e.g., "10m", "30m")
	DeployTimeout                string             `json:"deploy_timeout,omitempty"` // Duration string for deploy operations (e.g., "30m", "1h")
	MaxAutoRetries               *int               `json:"max_auto_retries,omitempty"`
	SkipNoops                    *bool              `json:"skip_noops,omitempty"`
	Toggleable                   *bool              `json:"toggleable,omitempty"`
	DefaultEnabled               *bool              `json:"default_enabled,omitempty"`
	AutoApproveOnPoliciesPassing *bool              `json:"auto_approve_on_policies_passing,omitempty"`

	Teardown *ComponentTeardownRequest `json:"teardown,omitempty"`

	AppConfigID string `json:"app_config_id"`

	Dependencies      []string                      `json:"dependencies"`
	References        []string                      `json:"references"`
	Checksum          string                        `json:"checksum"`
	DriftSchedule     *string                       `json:"drift_schedule,omitempty" validate:"omitempty,cron_schedule"`
	OperationRoles    map[app.OperationType]*string `json:"operation_roles,omitempty"`
	KubernetesContext string                        `json:"kubernetes_context,omitempty"`
}

type ComponentTeardownRequest struct {
	// Resource or module addresses removed from state instead of destroyed on teardown.
	Retain []string `json:"retain,omitempty"`
}

func (c *ComponentTeardownRequest) toConfig() *config.ComponentTeardownConfig {
	if c == nil {
		return nil
	}
	return &config.ComponentTeardownConfig{Retain: c.Retain}
}

const MinTerraformVersion = "1.8.0"

func (c *CreateTerraformModuleComponentConfigRequest) toConfig() *config.TerraformModuleComponentConfig {
	variablesFiles := make([]config.TerraformVariablesFile, 0, len(c.VariablesFiles))
	for _, contents := range c.VariablesFiles {
		variablesFiles = append(variablesFiles, config.TerraformVariablesFile{Contents: contents})
	}

	return &config.TerraformModuleComponentConfig{
		VarsMap:        build.DerefMap(c.Variables),
		EnvVarMap:      build.DerefMap(c.EnvVars),
		VariablesFiles: variablesFiles,
	}
}

func (c *CreateTerraformModuleComponentConfigRequest) buildInput(componentID string, depIDs []string) build.ComponentConnectionInput {
	return build.ComponentConnectionInput{
		ComponentID:                  componentID,
		AppConfigID:                  c.AppConfigID,
		References:                   c.References,
		Checksum:                     c.Checksum,
		DependencyIDs:                depIDs,
		BuildTimeout:                 c.BuildTimeout,
		DeployTimeout:                c.DeployTimeout,
		MaxAutoRetries:               c.MaxAutoRetries,
		SkipNoops:                    c.SkipNoops,
		Toggleable:                   c.Toggleable,
		DefaultEnabled:               c.DefaultEnabled,
		AutoApproveOnPoliciesPassing: c.AutoApproveOnPoliciesPassing,
		DriftSchedule:                c.DriftSchedule,
		OperationRoles:               toConfigOperationRoles(c.OperationRoles),
		KubernetesContextName:        c.KubernetesContext,
		Teardown:                     c.Teardown.toConfig(),
	}
}

func (c *CreateTerraformModuleComponentConfigRequest) Validate(v *validator.Validate, latestVersion string) error {
	if err := v.Struct(c); err != nil {
		return validatorPkg.FormatValidationError(err)
	}

	if c.OperationRoles != nil {
		for operation := range c.OperationRoles {
			if !slices.Contains(app.ValidOperations, operation) {
				return fmt.Errorf("invalid operation type: %s. Valid operations: %v", operation, app.ValidOperations)
			}
		}
	}

	if c.Version != "" {
		if err := c.validateVersion(latestVersion); err != nil {
			return fmt.Errorf("invalid version %s: %w", c.Version, err)
		}
	}

	if err := c.basicVCSConfigRequest.Validate(); err != nil {
		return err
	}

	// Validate timeouts if provided
	if c.BuildTimeout != "" {
		if err := validation.ValidateBuildTimeout(c.BuildTimeout); err != nil {
			return err
		}
	}
	if c.DeployTimeout != "" {
		if err := validation.ValidateDeployTimeout(c.DeployTimeout); err != nil {
			return err
		}
	}
	if c.MaxAutoRetries != nil {
		if err := validation.ValidateMaxAutoRetries(*c.MaxAutoRetries); err != nil {
			return err
		}
	}

	return nil
}

func (c *CreateTerraformModuleComponentConfigRequest) validateVersion(latestVersion string) error {
	minConstraint := fmt.Sprintf(">= %s", MinTerraformVersion)
	maxConstraint := fmt.Sprintf("<= %s", latestVersion)
	constraint, err := semver.NewConstraint(fmt.Sprintf("%s, %s", minConstraint, maxConstraint))
	if err != nil {
		return fmt.Errorf("failed to create version constraint: %w", err)
	}

	version, err := semver.NewVersion(c.Version)
	if err != nil {
		return fmt.Errorf("failed to parse version %s: %w", c.Version, err)
	}

	if !constraint.Check(version) {
		return fmt.Errorf("version %s does not satisfy constraint %s", c.Version, constraint)
	}

	return nil
}

// @ID						CreateAppTerraformModuleComponentConfig
// @Summary				create a terraform component config
// @Description.markdown	create_terraform_component_config.md
// @Param					req				body	CreateTerraformModuleComponentConfigRequest	true	"Input"
// @Param					app_id			path	string										true	"app ID"
// @Param					component_id	path	string										true	"component ID"
// @Tags					components
// @Accept					json
// @Produce				json
// @Security				APIKey
// @Security				OrgID
// @Failure				400	{object}	stderr.ErrResponse
// @Failure				401	{object}	stderr.ErrResponse
// @Failure				403	{object}	stderr.ErrResponse
// @Failure				404	{object}	stderr.ErrResponse
// @Failure				409	{object}	stderr.ErrResponse
// @Failure				500	{object}	stderr.ErrResponse
// @Success				201	{object}	app.TerraformModuleComponentConfig
// @Router					/v1/apps/{app_id}/components/{component_id}/configs/terraform-module [POST]
func (s *service) CreateAppTerraformModuleComponentConfig(ctx *gin.Context) {
	appID := ctx.Param("app_id")
	cmpID := ctx.Param("component_id")
	_, err := s.getAppComponent(ctx, appID, cmpID)
	if err != nil {
		ctx.Error(fmt.Errorf("unable to get component: %w", err))
		return
	}

	// reuse the same logic as non-app scoped endpoint
	s.CreateTerraformModuleComponentConfig(ctx)
}

// @ID						CreateTerraformModuleComponentConfig
// @Summary				create a terraform component config
// @Description.markdown	create_terraform_component_config.md
// @Param					req				body	CreateTerraformModuleComponentConfigRequest	true	"Input"
// @Param					component_id	path	string										true	"component ID"
// @Tags					components
// @Accept					json
// @Produce				json
// @Security				APIKey
// @Security				OrgID
// @Deprecated 	  true
// @Failure				400	{object}	stderr.ErrResponse
// @Failure				401	{object}	stderr.ErrResponse
// @Failure				403	{object}	stderr.ErrResponse
// @Failure				404	{object}	stderr.ErrResponse
// @Failure				409	{object}	stderr.ErrResponse
// @Failure				500	{object}	stderr.ErrResponse
// @Success				201	{object}	app.TerraformModuleComponentConfig
// @Router					/v1/components/{component_id}/configs/terraform-module [POST]
func (s *service) CreateTerraformModuleComponentConfig(ctx *gin.Context) {
	cmpID := ctx.Param("component_id")

	var req CreateTerraformModuleComponentConfigRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		ctx.Error(stderr.NewInvalidRequest(err))
		return
	}

	latestVersion, err := s.tfClient.GetLatestVersion()
	if err != nil {
		ctx.Error(fmt.Errorf("unable to fetch latest terraform version: %w", err))
		return
	}

	if req.Version == "" {
		req.Version = latestVersion
	}

	if err := req.Validate(s.v, latestVersion); err != nil {
		ctx.Error(stderr.NewInvalidRequest(err))
		return
	}

	cfg, err := s.createTerraformModuleComponentConfig(ctx.Request.Context(), cmpID, &req)
	if err != nil {
		ctx.Error(fmt.Errorf("unable to create component cfg: %w", err))
		return
	}

	if err := s.onConfigCreated(ctx, cmpID, app.ComponentTypeTerraformModule); err != nil {
		ctx.Error(err)
		return
	}

	ctx.JSON(http.StatusCreated, cfg)
}

func (s *service) createTerraformModuleComponentConfig(ctx context.Context, cmpID string, req *CreateTerraformModuleComponentConfigRequest) (*app.TerraformModuleComponentConfig, error) {
	parentCmp, err := s.getComponentWithParents(ctx, cmpID)
	if err != nil {
		return nil, err
	}

	if err := require.AppConfigInApp(ctx, s.db, parentCmp.AppID, req.AppConfigID); err != nil {
		return nil, err
	}

	depIDs, err := s.helpers.GetComponentIDs(ctx, parentCmp.AppID, req.Dependencies)
	if err != nil {
		return nil, errors.Wrap(err, "unable to get component ids")
	}

	// build component config
	connectedGithubVCSConfig, err := req.connectedGithubVCSConfig(ctx, parentCmp, s.vcsHelpers)
	if err != nil {
		return nil, fmt.Errorf("invalid connected github config: %w", err)
	}

	publicGitVCSConfig, err := req.publicGitVCSConfig(ctx, parentCmp, s.vcsHelpers)
	if err != nil {
		return nil, fmt.Errorf("invalid public vcs config: %w", err)
	}

	vcs := build.VCS{Github: connectedGithubVCSConfig, Public: publicGitVCSConfig}

	cfg, err := build.TerraformModuleComponentConfig(req.toConfig(), vcs, req.Version)
	if err != nil {
		return nil, stderr.NewInvalidRequest(err)
	}

	componentConfigConnection, err := build.ComponentConnection(req.buildInput(parentCmp.ID, depIDs))
	if err != nil {
		return nil, stderr.NewInvalidRequest(err)
	}
	componentConfigConnection.TerraformModuleComponentConfig = cfg

	if res := s.db.WithContext(ctx).Create(componentConfigConnection); res.Error != nil {
		return nil, fmt.Errorf("unable to create terraform component config connection: %w", res.Error)
	}

	err = s.helpers.UpdateComponentType(ctx, cmpID, app.ComponentTypeTerraformModule)
	if err != nil {
		return nil, fmt.Errorf("unable to update component type: %w", err)
	}

	return cfg, nil
}

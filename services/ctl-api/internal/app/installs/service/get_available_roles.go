package service

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"

	"github.com/nuonco/nuon/pkg/principal"
	"github.com/nuonco/nuon/pkg/render"
	"github.com/nuonco/nuon/pkg/types/state"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
	operationroles "github.com/nuonco/nuon/services/ctl-api/internal/pkg/operation-roles"
)

type AvailableRole struct {
	Name     string `json:"name"`
	ARN      string `json:"arn"`
	RoleType string `json:"role_type"`
	Default  bool   `json:"default"`
}

type AvailableRolesResponse struct {
	Roles []AvailableRole `json:"roles"`
}

// @ID						GetAvailableRoles
// @Summary				get available IAM roles for a specific operation
// @Description.markdown	get_available_roles.md
// @Param					install_id					path	string	true	"install ID"
// @Param					principal_type				query	principal.Type	false	"principal type: component, sandbox, action"
// @Param					operation_type				query	app.OperationType	false	"operation type: provision, reprovision, deprovision, deploy, teardown, trigger, sync_secrets"
// @Param					workflow_type				query	app.WorkflowType	false	"parent workflow type used to preview the default role"
// @Param					principal_id				query	string	false	"component ID (required for component) or action workflow ID (omit for adhoc actions)"
// @Tags					installs
// @Accept					json
// @Produce				json
// @Security				APIKey
// @Security				OrgID
// @Failure				400	{object}	stderr.ErrResponse
// @Failure				401	{object}	stderr.ErrResponse
// @Failure				403	{object}	stderr.ErrResponse
// @Failure				404	{object}	stderr.ErrResponse
// @Failure				500	{object}	stderr.ErrResponse
// @Success				200	{object}	AvailableRolesResponse
// @Router					/v1/installs/{install_id}/available-roles [GET]
func (s *service) GetAvailableRoles(ctx *gin.Context) {
	org, err := cctx.OrgFromContext(ctx)
	if err != nil {
		ctx.Error(err)
		return
	}

	installID := ctx.Param("install_id")
	principalType := ctx.Query("principal_type")
	operationType := ctx.Query("operation_type")
	principalID := ctx.Query("principal_id")
	workflowType := app.WorkflowType(ctx.Query("workflow_type"))
	var flw *app.Workflow
	if workflowType != "" {
		if !slices.Contains(app.AllWorkflowTypes(), workflowType) {
			ctx.Error(stderr.ErrUser{
				Err:         fmt.Errorf("unsupported workflow_type: %s", workflowType),
				Description: "workflow_type must be a supported workflow type",
			})
			return
		}
		flw = &app.Workflow{}
		if !s.cfg.UseLegacyMaintenanceRoleDefault {
			flw.Type = workflowType
		}
	}

	if err := validateRoleSelectionParams(principalType, operationType); err != nil {
		ctx.Error(stderr.ErrUser{
			Err:         err,
			Description: err.Error(),
		})
		return
	}

	install, err := s.getInstall(ctx, installID)
	if err != nil {
		ctx.Error(fmt.Errorf("unable to get install: %w", err))
		return
	}

	roles, err := s.availableRolesForInstall(ctx, org.ID, install, principalType, operationType, principalID, flw)
	if err != nil {
		ctx.Error(err)
		return
	}

	ctx.JSON(http.StatusOK, AvailableRolesResponse{Roles: roles})
}

func (s *service) availableRolesForInstall(
	ctx context.Context,
	orgID string,
	install *app.Install,
	principalType, operationType, principalID string,
	flw *app.Workflow,
) ([]AvailableRole, error) {
	appCfg, err := s.appsHelpers.GetFullAppConfig(ctx, install.AppConfigID, false)
	if err != nil {
		return nil, fmt.Errorf("unable to get app config: %w", err)
	}

	// Display surface: rendered role names can interpolate install inputs, so
	// render against redacted state to keep sensitive input values out of the
	// response.
	installState, err := s.helpers.GetInstallState(ctx, install.ID, true, false)
	if err != nil {
		return nil, fmt.Errorf("unable to get install state: %w", err)
	}

	installStack, err := s.getInstallStack(ctx, install.ID, orgID)
	if err != nil {
		return nil, fmt.Errorf("unable to get install stack: %w", err)
	}

	if installStack == nil {
		return []AvailableRole{}, nil
	}

	outputs := installStack.InstallStackOutputs
	var stackOutput app.StackOutput
	switch {
	case outputs.AWSStackOutputs != nil:
		stackOutput = outputs.AWSStackOutputs
	case outputs.AzureStackOutputs != nil:
		stackOutput = outputs.AzureStackOutputs
	case outputs.GCPStackOutputs != nil:
		stackOutput = outputs.GCPStackOutputs
	default:
		return []AvailableRole{}, nil
	}

	roles, err := buildAvailableRoles(stackOutput, appCfg, installState, operationType)
	if err != nil {
		return nil, fmt.Errorf("unable to build available roles: %w", err)
	}

	if (principalType != "" && operationType != "") || flw != nil {
		defaultRoleName, err := s.getDefaultRoleName(ctx, principal.Type(principalType), principalID, app.OperationType(operationType), appCfg, installStack, installState, flw)
		if err != nil {
			s.l.Warn("unable to determine default role", zap.Error(err))
		}

		if defaultRoleName != "" {
			for i := range roles {
				if roles[i].Name == defaultRoleName {
					roles[i].Default = true
					break
				}
			}
		}
	}

	return roles, nil
}

func (s *service) getDefaultRoleName(
	ctx context.Context,
	principalType principal.Type,
	principalID string,
	operationType app.OperationType,
	appCfg *app.AppConfig,
	installStack *app.InstallStack,
	installState *state.State,
	flw *app.Workflow,
) (string, error) {
	legacyAzureRoleFallback, err := s.featuresClient.FeatureEnabled(ctx, app.OrgFeatureAzureLegacyRoleFallback)
	if err != nil {
		return "", fmt.Errorf("unable to check azure legacy role fallback feature: %w", err)
	}
	legacyGCPRoleFallback := s.cfg.GCPLegacyRoleFallback

	switch principalType {
	case principal.TypeComponent:
		if principalID == "" {
			return "", fmt.Errorf("principal_id is required for component")
		}
		cmp, err := s.componentHelpers.GetComponent(ctx, principalID)
		if err != nil {
			return "", fmt.Errorf("unable to get component: %w", err)
		}
		if len(cmp.ComponentConfigs) == 0 {
			return "", fmt.Errorf("component has no configs")
		}
		latestConfig := &cmp.ComponentConfigs[0]
		latestConfig.Component = *cmp
		installDeploy := &app.InstallDeploy{
			Type: app.InstallDeployTypeApply,
		}
		if operationType == app.OperationTeardown {
			installDeploy.Type = app.InstallDeployTypeTeardown
		}
		roleSelection, _, err := operationroles.GetRoleForDeploy(s.l, appCfg, installDeploy, latestConfig, installStack, installState, flw, legacyAzureRoleFallback, legacyGCPRoleFallback)
		if err != nil {
			return "", err
		}
		return roleSelection.RoleName, nil

	case principal.TypeSandbox:
		if operationType == app.OperationSyncSecrets {
			roleSelection, err := operationroles.GetRoleForSecretSync(s.l, appCfg, installStack, installState, "", legacyAzureRoleFallback, legacyGCPRoleFallback)
			if err != nil {
				return "", err
			}
			return roleSelection.RoleName, nil
		}
		var runType app.SandboxRunType
		switch operationType {
		case app.OperationDeprovision:
			runType = app.SandboxRunTypeDeprovision
		case app.OperationReprovision:
			runType = app.SandboxRunTypeReprovision
		default:
			runType = app.SandboxRunTypeProvision
		}
		run := &app.InstallSandboxRun{
			RunType: runType,
		}
		roleSelection, _, err := operationroles.GetRoleForSandbox(s.l, appCfg, run, installStack, installState, legacyAzureRoleFallback, legacyGCPRoleFallback)
		if err != nil {
			return "", err
		}
		return roleSelection.RoleName, nil

	case principal.TypeAction:
		run := &app.InstallActionWorkflowRun{}
		if principalID != "" {
			actionWorkflowCfg, err := s.actionsHelpers.GetActionWorkflowConfig(ctx, principalID, appCfg.ID)
			if err != nil {
				return "", fmt.Errorf("unable to get action workflow config: %w", err)
			}
			var actionWorkflow app.ActionWorkflow
			if res := s.db.WithContext(ctx).Where(&app.ActionWorkflow{ID: actionWorkflowCfg.ActionWorkflowID}).First(&actionWorkflow); res.Error != nil {
				return "", fmt.Errorf("unable to get action workflow: %w", res.Error)
			}
			actionWorkflowCfg.ActionWorkflow = actionWorkflow
			run.ActionWorkflowConfig = *actionWorkflowCfg
		}

		roleSelection, _, err := operationroles.GetRoleForAction(s.l, appCfg, run, installStack, installState, flw, legacyAzureRoleFallback, legacyGCPRoleFallback)
		if err != nil {
			return "", err
		}
		return roleSelection.RoleName, nil

	case "":
		if flw != nil {
			return operationroles.RenderRoleName(operationroles.DefaultRoleForWorkflowType(appCfg, flw.Type), installState)
		}
		return "", nil

	default:
		return "", fmt.Errorf("unsupported principal type: %s", principalType)
	}
}

func buildAvailableRoles(stackOutputs app.StackOutput, appCfg *app.AppConfig, state *state.State, operationType string) ([]AvailableRole, error) {
	roles := []AvailableRole{}

	if stackOutputs == nil {
		return roles, nil
	}

	stateMap, err := state.AsMap()
	if err != nil {
		return nil, fmt.Errorf("unable to get install state map: %w", err)
	}

	customRoles, err := stackOutputs.CustomRoles()
	if err != nil {
		return nil, fmt.Errorf("unable to fetch custom roles %w", err)
	}
	for name, arn := range customRoles {
		rendered, err := render.RenderV2(name, stateMap)
		if err != nil {
			return nil, fmt.Errorf("unable to render provision role name: %w", err)
		}
		roles = append(roles, AvailableRole{
			Name:     rendered,
			ARN:      arn,
			RoleType: "custom",
		})
	}

	breakGlassRoles, err := stackOutputs.BreakGlassRoles()
	if err != nil {
		return nil, fmt.Errorf("unable to fetch break glass roles %w", err)
	}
	for name, arn := range breakGlassRoles {
		rendered, err := render.RenderV2(name, stateMap)
		if err != nil {
			return nil, fmt.Errorf("unable to render provision role name: %w", err)
		}
		roles = append(roles, AvailableRole{
			Name:     rendered,
			ARN:      arn,
			RoleType: "break_glass",
		})
	}

	provisionRoleID, err := stackOutputs.ProvisionRoleID()
	if err != nil {
		return nil, fmt.Errorf("unable to fetch provision role %w", err)
	}
	if provisionRoleID != "" {
		rendered, err := render.RenderV2(appCfg.PermissionsConfig.ProvisionRole.Name, stateMap)
		if err != nil {
			return nil, fmt.Errorf("unable to render provision role name: %w", err)
		}
		roles = append(roles, AvailableRole{
			Name:     rendered,
			ARN:      provisionRoleID,
			RoleType: "provision",
		})
	}

	deprovisionRoleID, err := stackOutputs.DeprovisionRoleID()
	if err != nil {
		return nil, fmt.Errorf("unable to fetch deprovision role %w", err)
	}
	if deprovisionRoleID != "" {
		rendered, err := render.RenderV2(appCfg.PermissionsConfig.DeprovisionRole.Name, stateMap)
		if err != nil {
			return nil, fmt.Errorf("unable to render deprovision role name: %w", err)
		}
		roles = append(roles, AvailableRole{
			Name:     rendered,
			ARN:      deprovisionRoleID,
			RoleType: "deprovision",
		})
	}

	maintenanceRoleID, err := stackOutputs.MaintenanceRoleID()
	if err != nil {
		return nil, fmt.Errorf("unable to fetch maintenance role %w", err)
	}
	if maintenanceRoleID != "" {
		rendered, err := render.RenderV2(appCfg.PermissionsConfig.MaintenanceRole.Name, stateMap)
		if err != nil {
			return nil, fmt.Errorf("unable to render maintenance role name: %s", err)
		}
		roles = append(roles, AvailableRole{
			Name:     rendered,
			ARN:      maintenanceRoleID,
			RoleType: "maintenance",
		})
	}

	return roles, nil
}

func validateRoleSelectionParams(principalType, operationType string) error {
	if principalType != "" {
		if err := validatePrincipalType(principalType); err != nil {
			return err
		}
	}
	if operationType != "" {
		if err := validateOperationType(operationType); err != nil {
			return err
		}
	}
	return nil
}

func validatePrincipalType(principalType string) error {
	if principalType == "" {
		return errors.New("principal_type is required")
	}

	for _, validType := range principal.ValidTypes {
		if principalType == string(validType) {
			return nil
		}
	}

	return fmt.Errorf("principal_type must be one of: component, sandbox, action (got: %s)", principalType)
}

func validateOperationType(operationType string) error {
	if operationType == "" {
		return errors.New("operation_type is required")
	}

	for _, validOp := range app.ValidOperations {
		if operationType == string(validOp) {
			return nil
		}
	}

	return fmt.Errorf("operation_type must be one of: provision, reprovision, deprovision, deploy, teardown, trigger, sync_secrets (got: %s)", operationType)
}

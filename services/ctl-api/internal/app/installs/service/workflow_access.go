package service

import (
	"context"

	"github.com/gin-gonic/gin"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	installlookup "github.com/nuonco/nuon/services/ctl-api/internal/app/installs/lookup"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/require"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
)

type workflowAccess uint8

const (
	workflowInspect workflowAccess = iota
	workflowContinue
	workflowCancel
)

func workflowDescription(mode workflowAccess) require.RequirementDescription {
	if mode == workflowInspect {
		return require.RequirementDescription{Kind: "all", Operations: []permissions.OperationID{permissions.WorkflowRead}}
	}
	description := require.RequirementDescription{Kind: "all", Operations: []permissions.OperationID{permissions.InstallExecute}}
	if mode == workflowContinue {
		description.Kind = "dynamic"
		description.Conditional = []require.ConditionalOperation{
			{Operation: permissions.InstallConfigure, When: "continuing an install configuration workflow, except drift resolution"},
			{Operation: permissions.ActionAdhocExecute, When: "continuing an ad-hoc action workflow"},
			{Operation: permissions.AppAutomationManage, When: "continuing an app-owned automation workflow"},
		}
	}
	return description
}

func (s *service) workflowRoute(router gin.IRouter, mode workflowAccess) *gin.RouterGroup {
	return require.NativeRoute(router, require.All(func(ctx *gin.Context) ([]authz.Requirement, error) {
		orgID, err := cctx.OrgIDFromContext(ctx)
		if err != nil {
			return nil, err
		}
		id := ctx.Param("workflow_id")
		if id == "" {
			id = ctx.Param("install_workflow_id")
		}
		workflow, err := s.resolveWorkflow(ctx.Request.Context(), orgID, id)
		if err != nil {
			return nil, err
		}
		cctx.SetResolvedWorkflowGinContext(ctx, workflow)
		return s.workflowRequirements(ctx.Request.Context(), workflow, mode)
	}).Describe(workflowDescription(mode)))
}

func (s *service) workflowCollection(ctx *gin.Context) (*authz.Resources, error) {
	orgID, err := cctx.OrgIDFromContext(ctx)
	if err != nil {
		return nil, err
	}
	if ref := ctx.Param("install_id"); ref != "" {
		install, err := installlookup.ByRef(ctx.Request.Context(), s.db, orgID, ref)
		if err != nil {
			return nil, err
		}
		for i := range ctx.Params {
			if ctx.Params[i].Key == "install_id" {
				ctx.Params[i].Value = install.ID
			}
		}
	}
	return installlookup.WorkflowResources(ctx.Request.Context(), s.db, orgID)
}

func (s *service) installWorkflowRetryRequirements(ctx *gin.Context) ([]authz.Requirement, error) {
	orgID, err := cctx.OrgIDFromContext(ctx)
	if err != nil {
		return nil, err
	}
	var req RetryWorkflowRequest
	if err := ctx.ShouldBindBodyWithJSON(&req); err != nil {
		return nil, stderr.NewInvalidRequest(err)
	}
	install, err := installlookup.ByRef(ctx.Request.Context(), s.db, orgID, ctx.Param("install_id"))
	if err != nil {
		return nil, err
	}
	workflow, _, err := s.resolveWorkflowStep(ctx.Request.Context(), orgID, req.WorkflowID, req.StepID)
	if err != nil {
		return nil, err
	}
	if workflow.OwnerType != "installs" || workflow.OwnerID != install.ID {
		return nil, authz.ErrDenied
	}
	for i := range ctx.Params {
		if ctx.Params[i].Key == "install_id" {
			ctx.Params[i].Value = install.ID
		}
	}
	cctx.SetResolvedWorkflowGinContext(ctx, workflow)
	return s.workflowRequirements(ctx.Request.Context(), workflow, workflowContinue)
}

// Workflow controls use install execution authority. Continuing configuration,
// ad-hoc code or app automation also checks that originating capability.
// Cancellation only needs the workflow's scope, even after targets disappear.
func (s *service) workflowRequirements(ctx context.Context, workflow *app.Workflow, mode workflowAccess) ([]authz.Requirement, error) {
	target, err := installlookup.WorkflowTarget(ctx, s.db, workflow.OrgID, workflow.ID)
	if err != nil {
		return nil, err
	}
	operation := permissions.InstallExecute
	if mode == workflowInspect {
		operation = permissions.WorkflowRead
	}
	requirements := []authz.Requirement{{Operation: operation, Target: target}}
	if mode == workflowInspect || mode == workflowCancel {
		return requirements, nil
	}
	if mode != workflowContinue {
		return nil, authz.ErrDenied
	}
	if target.AppID == "" {
		return nil, authz.ErrDenied
	}
	if target.InstallID == "" {
		switch workflow.OwnerType {
		case "apps", "app_branches", "app_branch_configs":
			switch workflow.Type {
			case app.WorkflowTypeAppConfigBuild, app.WorkflowTypeAppInstallSync, app.WorkflowTypeAppBranchesRun,
				app.WorkflowTypeAppBranchesConfigRepoUpdate, app.WorkflowTypeAppBranchesComponentRepoUpdate:
				return append(requirements, authz.Requirement{Operation: permissions.AppAutomationManage, Target: target}), nil
			}
		}
		return nil, authz.ErrDenied
	}
	if workflow.OwnerType != "installs" || workflow.OwnerID != target.InstallID {
		return nil, authz.ErrDenied
	}
	underlying, err := s.workflowExecutionOperation(ctx, workflow, target)
	if err != nil {
		return nil, err
	}
	if underlying == permissions.InstallExecute {
		return requirements, nil
	}
	install := permissions.Target{ResolvedTarget: permissions.ResolvedTarget{
		Scope: permissions.Scope{Kind: permissions.KindInstall, OrgID: target.OrgID, ID: target.InstallID},
		AppID: target.AppID, InstallID: target.InstallID,
	}}
	return append(requirements, authz.Requirement{Operation: underlying, Target: install}), nil
}

func (s *service) workflowExecutionOperation(ctx context.Context, workflow *app.Workflow, target permissions.Target) (permissions.OperationID, error) {
	var operation permissions.OperationID
	switch workflow.Type {
	case app.WorkflowTypeDeprovision, app.WorkflowTypeProvision, app.WorkflowTypeReprovision, app.WorkflowTypeReprovisionStack,
		app.WorkflowTypeReprovisionSandbox, app.WorkflowTypeDriftRunReprovisionSandbox,
		app.WorkflowTypeManualDeploy, app.WorkflowTypeDeployComponents, app.WorkflowTypeRecoverHelmRelease, app.WorkflowTypeDriftRun,
		app.WorkflowTypeDeprovisionSandbox, app.WorkflowTypeTeardownComponent, app.WorkflowTypeTeardownComponents,
		app.WorkflowTypeReconcile:
		operation = permissions.InstallExecute
	case app.WorkflowTypeInputUpdate, app.WorkflowTypeAppBranchConfigUpdate, app.WorkflowTypeAppInstallSync,
		app.WorkflowTypeComponentEnabled, app.WorkflowTypeComponentDisabled, app.WorkflowTypeSyncSecrets:
		operation = permissions.InstallConfigure
	case app.WorkflowTypeActionWorkflowRun:
		return s.actionWorkflowOperation(ctx, workflow, target)
	case app.WorkflowTypeRunbookRun:
		return s.runbookWorkflowOperation(ctx, workflow, target)
	default:
		return "", authz.ErrDenied
	}
	if value := workflow.Metadata[app.WorkflowMetadataKeyResolveDrift]; value != nil && *value == "true" {
		operation = permissions.InstallExecute
	}
	return operation, nil
}

// Action workflows share a type for configured and ad-hoc execution. Check the
// persisted references before choosing which execution permission they need.
func (s *service) actionWorkflowOperation(ctx context.Context, workflow *app.Workflow, target permissions.Target) (permissions.OperationID, error) {
	meta := func(key string) string {
		if value := workflow.Metadata[key]; value != nil {
			return *value
		}
		return ""
	}
	var runs []app.InstallActionWorkflowRun
	if err := s.db.WithContext(ctx).Where(app.InstallActionWorkflowRun{InstallWorkflowID: &workflow.ID}).Find(&runs).Error; err != nil {
		return "", err
	}
	adhoc := meta("adhoc_action") != "" || meta("adhoc_action_run_id") != ""
	var installed app.InstallActionWorkflow
	if adhoc {
		if meta("adhoc_action") != "true" || meta("trigger_type") != "adhoc" || meta("install_action_workflow_id") != "" ||
			len(runs) != 1 || runs[0].ID != meta("adhoc_action_run_id") {
			return "", authz.ErrDenied
		}
	} else {
		if meta("install_action_workflow_id") == "" {
			return "", authz.ErrDenied
		}
		if err := s.db.WithContext(ctx).Where(app.InstallActionWorkflow{
			ID: meta("install_action_workflow_id"), OrgID: target.OrgID, InstallID: target.InstallID,
		}).Take(&installed).Error; err != nil {
			return "", err
		}
		var definition app.ActionWorkflow
		if err := s.db.WithContext(ctx).Where(app.ActionWorkflow{
			ID: installed.ActionWorkflowID, OrgID: target.OrgID, AppID: target.AppID,
		}).Take(&definition).Error; err != nil {
			return "", err
		}
		if configID := meta("action_workflow_config_id"); configID != "" {
			var config app.ActionWorkflowConfig
			if err := s.db.WithContext(ctx).Where(app.ActionWorkflowConfig{
				ID: configID, OrgID: target.OrgID, AppID: target.AppID, ActionWorkflowID: installed.ActionWorkflowID,
			}).Take(&config).Error; err != nil {
				return "", err
			}
		}
	}
	for _, run := range runs {
		if run.OrgID != target.OrgID || run.InstallID != target.InstallID {
			return "", authz.ErrDenied
		}
		var notebookRuns int64
		if err := s.db.WithContext(ctx).Model(&app.NotebookCellRun{}).
			Where(app.NotebookCellRun{InstallActionWorkflowRunID: run.ID}).Count(&notebookRuns).Error; err != nil {
			return "", err
		}
		if notebookRuns != 0 {
			return "", authz.ErrDenied
		}
		if adhoc {
			if run.TriggerType != app.ActionWorkflowTriggerTypeAdHoc || run.TriggeredByType != "account" || run.InstallActionWorkflowID.Valid || run.ActionWorkflowConfigID.Valid {
				return "", authz.ErrDenied
			}
		} else {
			if !run.InstallActionWorkflowID.Valid || run.InstallActionWorkflowID.String != installed.ID || !run.ActionWorkflowConfigID.Valid || run.TriggerType == app.ActionWorkflowTriggerTypeAdHoc {
				return "", authz.ErrDenied
			}
			var config app.ActionWorkflowConfig
			if err := s.db.WithContext(ctx).Where(app.ActionWorkflowConfig{
				ID: run.ActionWorkflowConfigID.String, OrgID: target.OrgID, AppID: target.AppID, ActionWorkflowID: installed.ActionWorkflowID,
			}).Take(&config).Error; err != nil {
				return "", err
			}
		}
	}
	if adhoc {
		return permissions.ActionAdhocExecute, nil
	}
	return permissions.InstallExecute, nil
}

func (s *service) runbookWorkflowOperation(ctx context.Context, workflow *app.Workflow, target permissions.Target) (permissions.OperationID, error) {
	meta := func(key string) string {
		if value := workflow.Metadata[key]; value != nil {
			return *value
		}
		return ""
	}
	if meta("install_runbook_run_id") == "" || meta("install_runbook_id") == "" || meta("runbook_config_id") == "" || meta("install_id") != target.InstallID {
		return "", authz.ErrDenied
	}
	var run app.InstallRunbookRun
	if err := s.db.WithContext(ctx).Where(app.InstallRunbookRun{
		ID: meta("install_runbook_run_id"), OrgID: target.OrgID, InstallID: target.InstallID,
		InstallWorkflowID: &workflow.ID, InstallRunbookID: meta("install_runbook_id"), RunbookConfigID: meta("runbook_config_id"),
	}).Take(&run).Error; err != nil {
		return "", err
	}
	var installed app.InstallRunbook
	if err := s.db.WithContext(ctx).Where(app.InstallRunbook{ID: run.InstallRunbookID, OrgID: target.OrgID, InstallID: target.InstallID}).Take(&installed).Error; err != nil {
		return "", err
	}
	var config app.RunbookConfig
	if err := s.db.WithContext(ctx).Where(app.RunbookConfig{ID: run.RunbookConfigID, OrgID: target.OrgID, AppID: target.AppID, RunbookID: installed.RunbookID}).Take(&config).Error; err != nil {
		return "", err
	}
	targets, err := workflow.ExecutionTargets()
	if err != nil {
		return "", err
	}
	if targets != nil && (targets.AppID != target.AppID || targets.RunbookConfigID != config.ID || targets.AppConfigID != config.AppConfigID) {
		return "", authz.ErrDenied
	}
	return permissions.InstallExecute, nil
}

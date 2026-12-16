package helpers

import (
	"context"
	"fmt"

	"github.com/pkg/errors"
	"go.uber.org/zap"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/installs/signals/generateworkflowsteps"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/generics"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/driftresolution"
	signaldb "github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/signal/db"
)

func (s *Helpers) CreateWorkflowWithRole(
	ctx context.Context,
	installID string,
	workflowType app.WorkflowType,
	metadata map[string]string,
	planOnly bool,
	role string,
) (*app.Workflow, error) {
	return s.createWorkflow(
		ctx,
		installID,
		workflowType,
		metadata,
		planOnly,
		role,
		nil,
	)
}

func (s *Helpers) CreateWorkflow(
	ctx context.Context,
	installID string,
	workflowType app.WorkflowType,
	metadata map[string]string,
	planOnly bool,
	request *app.WorkflowRequest,
) (*app.Workflow, error) {
	return s.createWorkflow(
		ctx,
		installID,
		workflowType,
		metadata,
		planOnly,
		"",
		request,
	)
}

func (s *Helpers) createWorkflow(ctx context.Context,
	installID string,
	workflowType app.WorkflowType,
	metadata map[string]string,
	planOnly bool,
	role string,
	request *app.WorkflowRequest,
) (*app.Workflow, error) {
	ctx = cctx.Snapshot(ctx)
	installWorkflow, installName, err := s.prepareInstallWorkflow(ctx, installID, workflowType, metadata, planOnly, role, request)
	if err != nil {
		return nil, err
	}
	return s.insertInstallWorkflow(ctx, installWorkflow, installName)
}

func (s *Helpers) prepareInstallWorkflow(ctx context.Context,
	installID string,
	workflowType app.WorkflowType,
	metadata map[string]string,
	planOnly bool,
	role string,
	request *app.WorkflowRequest,
) (*app.Workflow, string, error) {
	if err := s.checkAWSMarketplaceStackWorkflow(ctx, installID, workflowType); err != nil {
		return nil, "", err
	}
	if err := s.CheckInstallRunnerForWorkflow(ctx, installID, workflowType, metadata); err != nil {
		return nil, "", err
	}
	approvalOption := app.InstallApprovalOptionPrompt
	installConfig, err := s.GetLatestInstallConfig(ctx, installID)
	if err != nil {
		return nil, "", errors.Wrap(err, "unable to set approval option")
	}

	if installConfig != nil {
		approvalOption = installConfig.ApprovalOption
	}

	metadata["install_id"] = installID
	var install app.Install
	if err := s.db.WithContext(ctx).Select("org_id", "name").Where(app.Install{ID: installID}).First(&install).Error; err != nil {
		return nil, "", errors.Wrap(err, "unable to get install")
	}
	if install.Name != "" {
		metadata[app.WorkflowMetadataKeyOwnerName] = install.Name
	}

	// Label the approval source so the UI can show where auto-approve came from
	approvalType := ""
	if approvalOption == app.InstallApprovalOptionApproveAll {
		approvalType = "install-config"
	}
	groupOption, err := s.rolloutGroupInstallApprovalOption(ctx, workflowType, metadata)
	if err != nil {
		return nil, "", errors.Wrap(err, "unable to set approval option")
	}
	if groupOption == app.InstallApprovalOptionApproveAll {
		approvalOption = groupOption
		approvalType = "install-group"
	}
	if approvalType != "" {
		metadata["approval_type"] = approvalType
	}

	status := app.NewCompositeStatus(ctx, app.StatusPending)
	if approvalType != "" {
		status.Metadata["approval_type"] = approvalType
	}

	installWorkflow := app.Workflow{
		OrgID:     install.OrgID,
		Type:      workflowType,
		OwnerID:   installID,
		OwnerType: "installs",
		Metadata:  generics.ToHstore(metadata),
		Status:    status,
		// DEPRECATED: for now we always abort on step errors
		StepErrorBehavior: app.StepErrorBehaviorAbort,
		ApprovalOption:    approvalOption,
		PlanOnly:          planOnly,
		Role:              role,
		Request:           request,
		GenerateStepsSignal: &signaldb.SignalData{
			Signal: &generateworkflowsteps.Signal{},
		},
	}

	return &installWorkflow, install.Name, nil
}

// rolloutGroupInstallApprovalOption returns the install group's
// install_approval_option for workflows started by an app branch group rollout.
// Every other workflow uses the install config alone.
func (s *Helpers) rolloutGroupInstallApprovalOption(ctx context.Context, workflowType app.WorkflowType, metadata map[string]string) (app.InstallApprovalOption, error) {
	groupID := metadata["install_group_id"]
	if workflowType != app.WorkflowTypeAppBranchConfigUpdate || groupID == "" {
		return app.InstallApprovalOptionPrompt, nil
	}

	var group app.AppBranchInstallGroup
	err := s.db.WithContext(ctx).Where(app.AppBranchInstallGroup{ID: groupID}).First(&group).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return app.InstallApprovalOptionPrompt, nil
	}
	if err != nil {
		return "", errors.Wrap(err, "unable to get install group")
	}
	return group.ResolvedInstallApprovalOption(), nil
}

func (s *Helpers) insertInstallWorkflow(ctx context.Context, installWorkflow *app.Workflow, installName string) (*app.Workflow, error) {
	metadata := workflowMetadataMap(installWorkflow)
	db := s.db.WithContext(ctx)
	create := func(tx *gorm.DB) error {
		return errors.Wrap(tx.Create(installWorkflow).Error, "unable to create install workflow")
	}
	guard := installWorkflow.Type == app.WorkflowTypeReconcile
	if !guard && DeploysToInstall(installWorkflow.Type, metadata, installWorkflow.PlanOnly) {
		enabled, err := s.featuresClient.OrgHasFeature(ctx, installWorkflow.OrgID, app.OrgFeatureReconcile)
		if err != nil {
			return nil, err
		}
		guard = enabled
		if !enabled {
			if err := s.checkActiveReconcile(ctx, installWorkflow.OwnerID, false); err != nil {
				return nil, err
			}
		}
	}
	if guard {
		err := db.Transaction(func(tx *gorm.DB) error {
			install, err := driftresolution.LockInstall(ctx, tx, installWorkflow.OwnerID)
			if err != nil {
				return err
			}
			if installWorkflow.Type != app.WorkflowTypeReconcile && install.EffectiveReconcileMode() != app.InstallReconcileModeOff {
				return reconcileModeConflict(install.ID, install.ReconcileMode)
			}
			if err := s.WithDB(tx).checkActiveReconcile(ctx, install.ID, true); err != nil {
				return err
			}
			return create(tx)
		})
		if err != nil {
			return nil, err
		}
	} else if err := create(db); err != nil {
		return nil, err
	}

	cctx.GetLogger(ctx, s.l).Info("flow telemetry",
		zap.String("flow_event", "workflow.created"),
		zap.String("install_id", installWorkflow.OwnerID),
		zap.String("install_name", installName),
		zap.String("workflow_id", installWorkflow.ID),
		zap.String("workflow_type", string(installWorkflow.Type)),
		zap.Bool("plan_only", installWorkflow.PlanOnly),
	)

	return installWorkflow, nil
}

// checkAWSMarketplaceStackWorkflow rejects stack reprovisions on AWS Marketplace
// installs, whose stack is owned by the buyer's CloudFormation and can only be
// updated there.
func (s *Helpers) checkAWSMarketplaceStackWorkflow(ctx context.Context, installID string, workflowType app.WorkflowType) error {
	if workflowType != app.WorkflowTypeReprovisionStack {
		return nil
	}
	var install app.Install
	if err := s.db.WithContext(ctx).Select("id", "labels").Where(app.Install{ID: installID}).First(&install).Error; err != nil {
		return errors.Wrap(err, "unable to get install")
	}
	if app.IsAWSMarketplaceInstall(&install) {
		return NewAWSMarketplaceStackWorkflowError(install.ID)
	}
	return nil
}

func NewAWSMarketplaceStackWorkflowError(installID string) error {
	return stderr.ErrUser{
		Err:         fmt.Errorf("install %s is an AWS Marketplace install", installID),
		Description: "This is an AWS Marketplace install: " + app.AWSMarketplaceStackUpdateHint + ".",
	}
}

// CheckInstallRunnerForWorkflow returns the conflict that creating this
// workflow would hit, so callers can reject before persisting anything.
func (s *Helpers) CheckInstallRunnerForWorkflow(ctx context.Context, installID string, workflowType app.WorkflowType, metadata map[string]string) error {
	if inputsOnlyUpdate(workflowType, metadata) {
		return nil
	}

	if workflowType.RequiresInstallRunner() && !stackChangeDefersRunnerGate(workflowType, metadata) {
		disabled, err := s.IsRunnerDisabled(ctx, installID)
		if err != nil {
			return err
		}
		if disabled {
			return NewRunnerDisabledConflict()
		}
	}

	if requiresLiveInstallRunner(workflowType, metadata) {
		active, err := s.HasActiveRunner(ctx, installID)
		if err != nil {
			return err
		}
		if !active {
			return NewNoActiveRunnerConflict()
		}
	}
	return nil
}

func inputsOnlyUpdate(workflowType app.WorkflowType, metadata map[string]string) bool {
	return workflowType == app.WorkflowTypeInputUpdate && metadata[app.WorkflowMetadataKeyInputsOnly] == "true"
}

func requiresLiveInstallRunner(workflowType app.WorkflowType, metadata map[string]string) bool {
	if inputsOnlyUpdate(workflowType, metadata) {
		return false
	}
	if stackChangeDefersRunnerGate(workflowType, metadata) {
		return false
	}
	return workflowType.RequiresLiveInstallRunner()
}

// stackChangeDefersRunnerGate reports whether this workflow is an app-branch
// config update whose stack apply can bring the install runner back. Creation
// must not reject it for an offline or disabled runner.
func stackChangeDefersRunnerGate(workflowType app.WorkflowType, metadata map[string]string) bool {
	return workflowType == app.WorkflowTypeAppBranchConfigUpdate &&
		metadata[app.WorkflowMetadataKeyStackChanged] == "true"
}

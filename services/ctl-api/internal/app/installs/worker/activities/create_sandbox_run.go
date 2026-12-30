package activities

import (
	"context"
	"fmt"

	"github.com/pkg/errors"

	"github.com/nuonco/nuon/pkg/generics"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/audit"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/buildselection"
)

type CreateSandboxRunRequest struct {
	InstallID         string             `validate:"required"`
	RunType           app.SandboxRunType `validate:"required"`
	WorkflowID        string             `validate:"required"`
	Role              string
	AppSandboxBuildID string
}

// @temporal-gen-v2 activity
func (a *Activities) CreateSandboxRun(ctx context.Context, req CreateSandboxRunRequest) (*app.InstallSandboxRun, error) {
	install, err := a.get(ctx, req.InstallID)
	if err != nil {
		return nil, fmt.Errorf("unable to get install: %w", err)
	}

	appConfigID, err := buildselection.InstallConfigID(ctx, a.db, install, req.WorkflowID)
	if err != nil {
		return nil, err
	}
	appCfg, err := a.appsHelpers.GetFullAppConfig(ctx, appConfigID, false)
	if err != nil {
		return nil, errors.Wrap(err, "unable to get full app config")
	}

	var status app.SandboxRunStatus
	switch req.RunType {
	case app.SandboxRunTypeProvision:
		status = app.SandboxRunStatusProvisioning
	case app.SandboxRunTypeReprovision:
		status = app.SandboxRunStatusReprovisioning
	case app.SandboxRunTypeDeprovision:
		status = app.SandboxRunStatusDeprovisioning
	default:
		return nil, fmt.Errorf("invalid run type: %s", req.RunType)
	}

	run := app.InstallSandboxRun{
		OrgID:              install.OrgID,
		RunType:            req.RunType,
		InstallID:          req.InstallID,
		AppSandboxConfigID: appCfg.SandboxConfig.ID,
		Status:             status,
		InstallWorkflowID:  generics.ToPtr(req.WorkflowID),
		Role:               req.Role,
		AppSandboxBuildID:  req.AppSandboxBuildID,
	}

	resCreateRun := a.db.WithContext(ctx).Create(&run)
	if resCreateRun.Error != nil {
		return nil, fmt.Errorf("unable to create install sandbox run: %w", resCreateRun.Error)
	}

	a.audit.Emit(ctx, audit.Event{
		Type:        audit.EventInstallSandboxRun,
		Message:     "install sandbox run created",
		Outcome:     audit.OutcomeStarted,
		InstallID:   req.InstallID,
		SubjectID:   run.ID,
		SubjectType: "install_sandbox_runs",
		Attrs: map[string]string{
			"sandbox_run.id":   run.ID,
			"sandbox_run.type": string(req.RunType),
			"flow_workflow.id": req.WorkflowID,
		},
	})

	return &run, nil
}

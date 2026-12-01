package activities

import (
	"context"
	"errors"
	"fmt"
	"maps"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/jackc/pgx/v5/pgtype"

	plantypes "github.com/nuonco/nuon/pkg/plans/types"
	"github.com/nuonco/nuon/pkg/types/state"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
)

type SaveRunnerJobPlanRequest struct {
	JobID         string                  `validate:"required"`
	CompositePlan plantypes.CompositePlan `validate:"required"`
	// Deprecated: but kept for backward compatibility
	PlanJSON string `validate:"required"`
}

// @temporal-gen-v2 activity
func (a *Activities) SaveRunnerJobPlan(ctx context.Context, req *SaveRunnerJobPlanRequest) error {
	if err := a.runnersHelpers.WriteJobPlan(
		ctx,
		req.JobID,
		[]byte(req.PlanJSON),
		req.CompositePlan,
	); err != nil {
		return fmt.Errorf("unable to write job plan: %w", err)
	}

	digest := ""
	if req.CompositePlan.DeployPlan != nil {
		digest = req.CompositePlan.DeployPlan.InputsDigest
	} else if req.CompositePlan.SandboxRunPlan != nil {
		digest = req.CompositePlan.SandboxRunPlan.InputsDigest
	}
	if req.CompositePlan.DeployPlan == nil && req.CompositePlan.SandboxRunPlan == nil {
		return nil
	}
	var job app.RunnerJob
	if err := a.db.WithContext(ctx).Select("id", "owner_id", "owner_type", "operation").
		Where(app.RunnerJob{ID: req.JobID}).First(&job).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		return fmt.Errorf("unable to get runner job for input evidence: %w", err)
	}

	var model any
	switch job.OwnerType {
	case "install_deploys":
		model = &app.InstallDeploy{}
	case "install_sandbox_runs":
		model = &app.InstallSandboxRun{}
	default:
		return nil
	}

	if err := a.recordOutputSnapshot(ctx, job, model, req.CompositePlan); err != nil {
		return fmt.Errorf("unable to record consumed outputs: %w", err)
	}
	if digest == "" {
		return nil
	}
	if err := a.recordInputSnapshot(ctx, job, digest, model, req.CompositePlan); err != nil {
		return fmt.Errorf("unable to record input snapshot: %w", err)
	}

	query := a.db.WithContext(ctx).Model(model).Where("id = ?", job.OwnerID)
	var err error
	switch job.Operation {
	case app.RunnerJobOperationTypeCreateApplyPlan, app.RunnerJobOperationTypeCreateTeardownPlan:
		updates := map[string]any{"planned_inputs_digest": digest}
		if job.OwnerType == "install_deploys" && job.Operation == app.RunnerJobOperationTypeCreateApplyPlan && req.CompositePlan.DeployPlan != nil {
			buildIDs, err := a.helpers.AppliedBuildIDs(ctx, req.CompositePlan.DeployPlan.InstallID)
			if err != nil {
				return fmt.Errorf("unable to get dependency builds: %w", err)
			}
			updates["dependency_build_ids"] = buildIDs
		}
		err = query.Updates(updates).Error
	case app.RunnerJobOperationTypeApplyPlan:
		err = query.Update("applied_inputs_digest", gorm.Expr("CASE WHEN planned_inputs_digest = ? THEN ? ELSE '' END", digest, digest)).Error
	}
	if err != nil {
		return fmt.Errorf("unable to save runner job input evidence: %w", err)
	}
	return nil
}

func (a *Activities) recordOutputSnapshot(ctx context.Context, job app.RunnerJob, model any, plan plantypes.CompositePlan) error {
	if job.Operation != app.RunnerJobOperationTypeCreateApplyPlan && job.Operation != app.RunnerJobOperationTypeApplyPlan {
		return nil
	}
	var values map[string]state.OutputValue
	installID := ""
	if plan.DeployPlan != nil {
		values, installID = plan.DeployPlan.ConsumedOutputs, plan.DeployPlan.InstallID
	} else if plan.SandboxRunPlan != nil {
		values, installID = plan.SandboxRunPlan.ConsumedOutputs, plan.SandboxRunPlan.InstallID
	}
	if values == nil {
		return nil
	}
	var owner struct{ OrgID string }
	if err := a.db.WithContext(ctx).Model(model).Select("org_id").Where("id = ?", job.OwnerID).Scan(&owner).Error; err != nil {
		return err
	}
	if owner.OrgID == "" || installID == "" {
		return fmt.Errorf("missing install or org for output snapshot")
	}
	if job.Operation == app.RunnerJobOperationTypeApplyPlan {
		var planned app.InstallOutputSnapshot
		err := a.db.WithContext(ctx).Table("install_output_snapshots s").Select("s.*").
			Joins("JOIN runner_jobs j ON j.id = s.runner_job_id").
			Where("s.owner_id = ? AND s.owner_type = ? AND s.install_id = ? AND s.org_id = ?", job.OwnerID, job.OwnerType, installID, owner.OrgID).
			Where("j.operation = ? AND j.status = ?", app.RunnerJobOperationTypeCreateApplyPlan, app.RunnerJobStatusFinished).
			Order("j.created_at DESC, j.id DESC").Take(&planned).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if err != nil || planned.Values == nil || !maps.EqualFunc(planned.Values, values, state.OutputValue.Equal) {
			values = nil
		} else {
			for name, value := range values {
				if old := planned.Values[name]; old.Sensitive == nil || *old.Sensitive {
					value.Sensitive = old.Sensitive
					values[name] = value
				}
			}
		}
	}
	for name, value := range values {
		if err := value.Redact(); err != nil {
			return err
		}
		values[name] = value
	}
	snapshot := app.InstallOutputSnapshot{
		RunnerJobID: job.ID, OrgID: owner.OrgID, InstallID: installID,
		OwnerID: job.OwnerID, OwnerType: job.OwnerType, Values: values,
	}
	return a.db.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&snapshot).Error
}

func (a *Activities) recordInputSnapshot(ctx context.Context, job app.RunnerJob, digest string, model any, plan plantypes.CompositePlan) error {
	installID := ""
	var digestInputs map[string]string
	switch {
	case plan.DeployPlan != nil:
		installID, digestInputs = plan.DeployPlan.InstallID, plan.DeployPlan.DigestInputs
	case plan.SandboxRunPlan != nil:
		installID, digestInputs = plan.SandboxRunPlan.InstallID, plan.SandboxRunPlan.DigestInputs
	}
	if digest == "" || installID == "" || digestInputs == nil {
		return nil
	}
	var owner struct{ OrgID string }
	if err := a.db.WithContext(ctx).Model(model).Select("org_id").Where("id = ?", job.OwnerID).Scan(&owner).Error; err != nil {
		return fmt.Errorf("unable to get owner org for input snapshot: %w", err)
	}
	if owner.OrgID == "" {
		return fmt.Errorf("owner %s has no org for input snapshot", job.OwnerID)
	}
	values := make(pgtype.Hstore, len(digestInputs))
	for name, value := range digestInputs {
		val := value
		values[name] = &val
	}
	snapshot := app.InstallInputSnapshot{
		OrgID:     owner.OrgID,
		InstallID: installID,
		Digest:    digest,
		Values:    values,
	}
	if err := a.db.WithContext(ctx).
		Clauses(clause.OnConflict{DoNothing: true}).
		Create(&snapshot).Error; err != nil {
		return fmt.Errorf("unable to insert input snapshot: %w", err)
	}
	return nil
}

package syncstatus

import (
	"maps"
	"slices"

	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx/keys"

	"gorm.io/gorm"

	"github.com/nuonco/nuon/pkg/shortid/domains"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
)

const (
	restartActorKey = "reconcile_restart_actor"
	maxSources      = 64
)

func reconcileMetadata() map[string]string {
	return map[string]string{app.WorkflowMetadataKeyResolveDrift: "true", "skip_components": "true"}
}

func attachExecution(tx *gorm.DB, wf *app.Workflow, install *app.Install, target *app.ReconcileTarget, retry *InstallReconcileRun) error {
	if retry != nil {
		wf.ReconcileCycleID = retry.ID
		wf.CycleSequence = retry.Workflows[len(retry.Workflows)-1].Sequence + 1
		wf.Request.Reconcile = &app.ReconcileTarget{Stage: retry.Stage, ResourceIDs: retry.resourceIDs, InputsID: retry.InputsID}
		wf.Request.PinnedAppConfigID = retry.AppConfigID
		return nil
	}
	if target.StartReason == "operator-request" {
		target.RequestedByID = keys.CreatedByIDFromContext(tx.Statement.Context)
	}
	if err := tx.Model(&app.AppBranchRun{}).Where(app.AppBranchRun{OrgID: install.OrgID, AppConfigID: install.AppConfigID}).
		Order("created_at DESC, id DESC").Limit(1).Pluck("id", &target.AppBranchRunID).Error; err != nil {
		return err
	}
	wf.ReconcileCycleID, wf.CycleSequence = domains.NewInstallReconcileCycleID(), 1
	wf.Request.PinnedAppConfigID = install.AppConfigID
	wf.Request.Reconcile = &app.ReconcileTarget{Stage: target.Stage, ResourceIDs: target.ResourceIDs, InputsID: target.InputsID}
	return tx.Create(&app.InstallReconcileCycle{
		ID: wf.ReconcileCycleID, OrgID: install.OrgID, InstallID: install.ID,
		AppConfigID: install.AppConfigID, ReconcileTarget: *target,
	}).Error
}

func (view *InstallReconcile) pinTarget(stage int, trigger, driftKind, predecessor string, source app.ReconcileSource) *app.ReconcileTarget {
	evidence := &app.ReconcileEvidence{}
	target := &app.ReconcileTarget{Stage: stage, InputsID: view.InputsID, Trigger: trigger, DriftKind: driftKind, PredecessorCycleID: predecessor, Evidence: evidence}
	prior := view.LatestRun
	switch {
	case predecessor != "" && trigger == "manual":
		target.StartReason = "restart"
		target.RequestedByID = prior.restartActor
	case trigger == "manual":
		target.StartReason = "operator-request"
	case predecessor != "" && prior.FollowUp:
		target.StartReason = "merged-follow-up"
	case predecessor != "":
		target.StartReason = "full-recheck"
	case driftKind != "":
		target.StartReason = "notification"
	default:
		target.StartReason = "continuous-enabled"
	}
	if prior != nil && (predecessor != "" || trigger == "manual") {
		evidence.Sources = slices.Clone(prior.Incoming)
		evidence.SourcesTruncated = prior.IncomingTruncated
	}
	if source.ID != "" && !slices.Contains(evidence.Sources, source) {
		evidence.Sources = append(evidence.Sources, source)
	}
	for _, hold := range view.Freezes {
		excluded := app.ReconcileFreezeExclusion{FreezeID: hold.ID, Origin: hold.ResourceName, Reason: hold.Reason, Resources: map[string]string{}}
		for _, r := range view.Resources {
			if r.Stage >= stage && slices.Contains(r.FrozenBy, hold.ResourceID) {
				excluded.Resources[r.ID] = r.Name
			}
		}
		if len(excluded.Resources) > 0 {
			evidence.Freezes = append(evidence.Freezes, excluded)
		}
	}
	for _, r := range view.Resources {
		if r.Stage < stage || len(r.FrozenBy) > 0 || (trigger == "continuous" && r.KeepsDrifting) {
			continue
		}
		target.ResourceIDs = append(target.ResourceIDs, r.ID)
		if !r.NeedsReconcile {
			continue
		}
		drift := app.ReconcileResourceDrift{
			ResourceID: r.ID, ResourceName: r.Name, Stage: r.Stage, Causes: r.DriftCauses,
			AppliedDeployID: r.AppliedDeployID, ExpectedBuildID: r.ExpectedBuildID,
			InputNames: slices.Sorted(maps.Keys(r.ChangedInputs)), OutputNames: slices.Sorted(maps.Keys(r.ChangedOutputs)),
		}
		if slices.Contains(r.DriftCauses, "state-drift") {
			drift.DriftCheckID = r.driftCheckID
		}
		for name, out := range r.ChangedOutputs {
			if out.SourceDeployID != "" {
				if drift.OutputDeployIDs == nil {
					drift.OutputDeployIDs = map[string]string{}
				}
				drift.OutputDeployIDs[name] = out.SourceDeployID
			}
		}
		evidence.Resources = append(evidence.Resources, drift)
	}
	return target
}

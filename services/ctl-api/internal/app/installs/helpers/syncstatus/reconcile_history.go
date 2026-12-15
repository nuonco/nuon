package syncstatus

import (
	"context"
	"encoding/json"
	"slices"
	"time"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"gorm.io/gorm"
)

type ReconcileAttempt struct {
	WorkflowID    string    `json:"workflow_id"`
	StepID        string    `json:"step_id"`
	ResourceID    string    `json:"resource_id"`
	Name          string    `json:"name"`
	CreatedAt     time.Time `json:"created_at"`
	Status        string    `json:"status"`
	Failure       string    `json:"failure,omitempty"`
	Failed        bool      `json:"failed"`
	FailureCount  int       `json:"failure_count,omitempty"`
	Automatic     bool      `json:"automatic"`
	GroupIdx      int       `json:"group_idx"`
	GroupRetryIdx int       `json:"group_retry_idx"`
} // @name service.ReconcileAttempt

type ReconcileHistory struct {
	Runs []InstallReconcileRun `json:"runs"`
	Next string                `json:"next,omitempty"`
} // @name service.ReconcileHistory

type ReconcileChangeSummary struct {
	Causes           []string       `json:"causes,omitempty"`
	ResourceNames    []string       `json:"resource_names,omitempty"`
	InputNames       []string       `json:"input_names,omitempty"`
	OutputNames      []string       `json:"output_names,omitempty"`
	SourceCounts     map[string]int `json:"source_counts,omitempty"`
	SourcesTruncated bool           `json:"sources_truncated,omitempty"`
}

func summarizeChanges(e *app.ReconcileEvidence) *ReconcileChangeSummary {
	summary := &ReconcileChangeSummary{SourceCounts: map[string]int{}, SourcesTruncated: e.SourcesTruncated}
	for _, source := range e.Sources {
		summary.SourceCounts[source.Kind]++
	}
	for _, resource := range e.Resources {
		if resource.ResourceName != "" && len(summary.ResourceNames) < 3 {
			summary.ResourceNames = append(summary.ResourceNames, resource.ResourceName)
		}
		summary.Causes = append(summary.Causes, resource.Causes...)
		summary.InputNames = append(summary.InputNames, resource.InputNames...)
		summary.OutputNames = append(summary.OutputNames, resource.OutputNames...)
	}
	for _, values := range []*[]string{&summary.Causes, &summary.InputNames, &summary.OutputNames} {
		slices.Sort(*values)
		*values = slices.Compact(*values)
	}
	return summary
}

const failedAttempt = `(coalesce(status->'metadata'->>'retry_type','') <> 'auto' AND
 (status->>'status' IN ('error','failed-pending-retry') OR
 status->'history' @> '[{"status":"error"}]' OR status->'history' @> '[{"status":"failed-pending-retry"}]'))`

func (s *Helpers) cycles(ctx context.Context, install *app.Install) *gorm.DB {
	return s.db.WithContext(ctx).Model(&app.InstallReconcileCycle{}).Where(app.InstallReconcileCycle{OrgID: install.OrgID, InstallID: install.ID})
}

func (s *Helpers) executions(ctx context.Context, install *app.Install) *gorm.DB {
	return s.db.WithContext(ctx).Model(&app.Workflow{}).Where(app.Workflow{OrgID: install.OrgID, OwnerID: install.ID, OwnerType: "installs", Type: app.WorkflowTypeReconcile})
}

func (s *Helpers) ReadReconcileSummary(ctx context.Context, install *app.Install) (*InstallReconcile, error) {
	view, err := s.ReadReconcile(ctx, install)
	if err != nil || view.LatestRun == nil {
		return view, err
	}
	var counts []struct {
		ResourceID string
		Failures   int
	}
	err = s.db.WithContext(ctx).Model(&app.WorkflowStep{}).Select("metadata->'reconcile_resource_id' AS resource_id, count(*) AS failures").Where("install_workflow_id IN (?)", s.executions(ctx, install).Select("id")).Where(failedAttempt).Group("metadata->'reconcile_resource_id'").Scan(&counts).Error
	if err != nil {
		return nil, err
	}
	byID := make(map[string]int, len(counts))
	for _, c := range counts {
		byID[c.ResourceID] = c.Failures
	}
	for i := range view.Resources {
		view.Resources[i].FailureCount = byID[view.Resources[i].ID]
	}
	return view, nil
}

func (s *Helpers) reconcileRuns(ctx context.Context, install *app.Install, q *gorm.DB, limit int) ([]InstallReconcileRun, error) {
	var cycles []app.InstallReconcileCycle
	if err := q.Order("created_at DESC,id DESC").Limit(limit).Find(&cycles).Error; err != nil || len(cycles) == 0 {
		return nil, err
	}
	ids := []string{}
	cycleIDs := make([]string, len(cycles))
	for i, c := range cycles {
		cycleIDs[i] = c.ID
		if c.AppBranchRunID != "" {
			ids = append(ids, c.AppBranchRunID)
		}
	}
	var workflows []app.Workflow
	if err := s.executions(ctx, install).Unscoped().Select("id, reconcile_cycle_id, cycle_sequence, name, type, status, metadata, started_at, finished_at, updated_at, deleted_at").Where("reconcile_cycle_id IN ?", cycleIDs).Order("cycle_sequence").Find(&workflows).Error; err != nil {
		return nil, err
	}
	byCycle := map[string][]app.Workflow{}
	for _, wf := range workflows {
		byCycle[wf.ReconcileCycleID] = append(byCycle[wf.ReconcileCycleID], wf)
	}
	sources := map[string]*InstallOverviewCommit{}
	if len(ids) > 0 {
		var branches []app.AppBranchRun
		if err := s.db.WithContext(ctx).Preload("VCSConnectionCommit").Where(app.AppBranchRun{OrgID: install.OrgID}).Where("id IN ?", ids).Find(&branches).Error; err != nil {
			return nil, err
		}
		for i := range branches {
			sources[branches[i].ID] = CommitFromRun(&branches[i])
		}
	}
	runs := make([]InstallReconcileRun, len(cycles))
	for i, c := range cycles {
		runs[i] = reconcileRun(&c, byCycle[c.ID])
		runs[i].BranchRun = sources[c.AppBranchRunID]
	}
	return runs, nil
}

func (s *Helpers) ReadReconcileCycle(ctx context.Context, install *app.Install, id string) (*InstallReconcileRun, error) {
	runs, err := s.reconcileRuns(ctx, install, s.cycles(ctx, install).Where("id = ?", id), 1)
	if err != nil {
		return nil, err
	}
	if len(runs) == 0 {
		return nil, gorm.ErrRecordNotFound
	}
	if err := s.loadAttempts(ctx, runs, "", false, false); err != nil {
		return nil, err
	}
	if evidence := runs[0].Evidence; evidence != nil && slices.ContainsFunc(evidence.Resources, func(r app.ReconcileResourceDrift) bool {
		return r.AppliedDeployID != "" && len(r.InputNames) > 0
	}) {
		var changes []byte
		if err := s.db.WithContext(ctx).Raw(cycleInputChanges, id, install.ID, install.OrgID, install.AppID).Row().Scan(&changes); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(changes, &runs[0].InputChanges); err != nil {
			return nil, err
		}
	}
	if evidence := runs[0].Evidence; evidence != nil && slices.ContainsFunc(evidence.Resources, func(r app.ReconcileResourceDrift) bool {
		return r.AppliedDeployID != "" && len(r.OutputDeployIDs) > 0
	}) {
		var changes []byte
		if err := s.db.WithContext(ctx).Raw(cycleOutputChanges, id, install.ID, install.OrgID).Row().Scan(&changes); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(changes, &runs[0].OutputChanges); err != nil {
			return nil, err
		}
	}
	return &runs[0], nil
}

const cycleInputChanges = `
SELECT coalesce(jsonb_object_agg(resource_id, items), '{}'::jsonb) FROM (
    SELECT r.resource_id, jsonb_object_agg(k, jsonb_build_object('old', s.values->k, 'new', i.values->k)) AS items
    FROM install_reconcile_cycles c
    CROSS JOIN LATERAL jsonb_to_recordset(c.evidence->'resources')
        r(resource_id text, applied_deploy_id text, input_names text[])
    CROSS JOIN LATERAL unnest(r.input_names) AS k
    JOIN install_inputs i ON i.id = c.install_inputs_id AND i.install_id = c.install_id AND i.org_id = c.org_id AND i.deleted_at = 0
    JOIN LATERAL (
        SELECT applied_inputs_digest FROM install_deploys
        WHERE id = r.applied_deploy_id AND install_component_id = r.resource_id AND org_id = c.org_id AND deleted_at = 0 AND updated_at <= c.created_at
        UNION ALL
        SELECT applied_inputs_digest FROM install_sandbox_runs
        WHERE id = r.applied_deploy_id AND install_sandbox_id = r.resource_id AND org_id = c.org_id AND deleted_at = 0 AND updated_at <= c.created_at
    ) d ON true
    JOIN install_input_snapshots s ON s.digest = d.applied_inputs_digest AND s.install_id = c.install_id AND s.org_id = c.org_id
    WHERE c.id = ? AND c.install_id = ? AND c.org_id = ?
      AND i.values->k <> '' AND s.values->k <> '' AND s.values->k <> i.values->k
      AND EXISTS (SELECT 1 FROM app_inputs ai WHERE ai.app_input_config_id = i.app_input_config_id
                  AND ai.name = k AND ai.sensitive = false AND ai.deleted_at = 0)
      AND NOT EXISTS (SELECT 1 FROM app_inputs ai JOIN app_input_configs ac ON ac.id = ai.app_input_config_id
                      WHERE ac.app_id = ? AND ai.name = k AND ai.sensitive)
    GROUP BY r.resource_id
) changes`

const cycleOutputChanges = `
WITH consumers AS MATERIALIZED (
    SELECT c.org_id, c.install_id, c.created_at, r.resource_id, r.output_names, r.output_deploy_ids,
           snap.values
    FROM install_reconcile_cycles c
    CROSS JOIN LATERAL jsonb_to_recordset(c.evidence->'resources')
        r(resource_id text, applied_deploy_id text, output_names text[], output_deploy_ids jsonb)
    CROSS JOIN LATERAL (
        SELECT CASE WHEN j.updated_at > c.created_at OR j.deleted_at <> 0 THEN NULL
        WHEN j.operation <> 'apply-plan' OR s.values = (
            SELECT ps.values FROM install_output_snapshots ps
            JOIN runner_jobs pj ON pj.id = ps.runner_job_id
            WHERE ps.install_id = c.install_id AND ps.org_id = c.org_id AND ps.owner_id = s.owner_id
              AND pj.operation = 'create-apply-plan' AND pj.status = 'finished'
              AND (pj.created_at, pj.id) < (j.created_at, j.id)
            ORDER BY pj.created_at DESC, pj.id DESC LIMIT 1
        ) THEN s.values END AS values
        FROM install_output_snapshots s JOIN runner_jobs j ON j.id = s.runner_job_id
        WHERE s.install_id = c.install_id AND s.org_id = c.org_id AND s.owner_id = r.applied_deploy_id
          AND j.status = 'finished'
        ORDER BY j.operation = 'apply-plan' DESC, j.created_at DESC, j.id DESC LIMIT 1
    ) snap
    WHERE c.id = ? AND c.install_id = ? AND c.org_id = ? AND r.output_deploy_ids IS NOT NULL
), refs AS (
    SELECT c.org_id, c.install_id, c.created_at, c.resource_id, name,
           c.values->name AS consumed, c.output_deploy_ids->>name AS deploy_id
    FROM consumers c CROSS JOIN LATERAL unnest(c.output_names) AS name
    WHERE strpos(name, '.outputs.') > 0 AND c.values->name->>'present' IS NOT NULL
      AND coalesce(c.values->name->>'value_digest', '') = ''
      AND coalesce(c.values->name->>'sensitive', 'false') = 'false'
), producers AS MATERIALIZED (
    SELECT o.owner_id, o.outputs, ic.component_id
    FROM (SELECT DISTINCT org_id, install_id, deploy_id, created_at FROM refs) p
    JOIN install_run_outputs_view_v1 o ON o.owner_type = 'install_deploys' AND o.owner_id = p.deploy_id
        AND o.org_id = p.org_id AND o.install_id = p.install_id
    JOIN install_components ic ON ic.id = o.resource_id
    WHERE o.known AND o.deleted_at = 0 AND NOT EXISTS (
        SELECT 1 FROM runner_jobs j WHERE j.owner_id = p.deploy_id AND (j.updated_at > p.created_at OR j.deleted_at <> 0)
    )
), changes AS (
    SELECT r.resource_id, jsonb_object_agg(r.name, jsonb_build_object(
        'old', r.consumed->'value', 'old_present', r.consumed->'present',
        'new', target.value, 'new_present', target.value IS NOT NULL,
        'source_component_id', p.component_id, 'source_deploy_id', r.deploy_id
    )) AS items
    FROM refs r JOIN producers p ON p.owner_id = r.deploy_id
    CROSS JOIN LATERAL (SELECT p.outputs #> string_to_array(substr(r.name, strpos(r.name, '.outputs.') + 9), '.') AS value) target
    WHERE (r.consumed->>'present')::boolean IS DISTINCT FROM (target.value IS NOT NULL)
       OR (target.value IS NOT NULL AND r.consumed->'value' IS DISTINCT FROM target.value)
    GROUP BY r.resource_id
)
SELECT coalesce(jsonb_object_agg(resource_id, items), '{}'::jsonb) FROM changes`

func (s *Helpers) ReadReconcileHistory(ctx context.Context, install *app.Install, resource, before string, failures, summary bool) (*ReconcileHistory, error) {
	const size = 10
	q := s.cycles(ctx, install)
	if before != "" {
		q = q.Where("(created_at,id) < (?)", s.cycles(ctx, install).Select("created_at,id").Where(app.InstallReconcileCycle{ID: before}))
	}
	if summary && resource != "" && !failures {
		q = q.Where("evidence->'resources' @> jsonb_build_array(jsonb_build_object('resource_id', ?::text))", resource)
		resource = ""
	} else if resource != "" || failures {
		steps := s.db.WithContext(ctx).Model(&app.WorkflowStep{}).Select("install_workflow_id").Where("install_workflow_id IN (?)", s.executions(ctx, install).Select("id"))
		if resource != "" {
			steps = steps.Where("metadata->'reconcile_resource_id' = ?", resource)
		}
		if failures {
			steps = steps.Where(failedAttempt)
		}
		q = q.Where("id IN (?)", s.executions(ctx, install).Select("reconcile_cycle_id").Where("id IN (?)", steps))
	}
	runs, err := s.reconcileRuns(ctx, install, q, size+1)
	if err != nil {
		return nil, err
	}
	history := &ReconcileHistory{Runs: runs}
	if len(runs) == 0 {
		return history, nil
	}
	if len(runs) > size {
		history.Next = runs[size-1].ID
		history.Runs = runs[:size]
	}
	for i := range history.Runs {
		run := &history.Runs[i]
		if run.Evidence != nil {
			run.ChangeSummary = summarizeChanges(run.Evidence)
			run.Evidence = nil
		}
	}
	return history, s.loadAttempts(ctx, history.Runs, resource, failures, summary)
}

func (s *Helpers) loadAttempts(ctx context.Context, runs []InstallReconcileRun, resource string, failures, summary bool) error {
	byID := map[string]*InstallReconcileRun{}
	ids := []string{}
	for i := range runs {
		run := &runs[i]
		for _, wf := range run.Workflows {
			byID[wf.WorkflowID] = run
			ids = append(ids, wf.WorkflowID)
		}
	}
	q := s.db.WithContext(ctx).Model(&app.WorkflowStep{}).Where("install_workflow_id IN ?", ids)
	if resource != "" {
		q = q.Where("metadata->'reconcile_resource_id' = ?", resource)
	}
	if failures || summary {
		q = q.Where(failedAttempt)
	}
	const fields = "id,install_workflow_id,metadata,name,status,created_at,group_idx,group_retry_idx"
	if summary {
		q = q.Select("DISTINCT ON (install_workflow_id) " + fields + ", count(*) OVER (PARTITION BY install_workflow_id) AS failure_count").Order("install_workflow_id, created_at DESC, id DESC")
	} else {
		q = q.Select(fields).Order("group_idx,group_retry_idx,idx,created_at,id")
	}
	var steps []struct {
		app.WorkflowStep
		FailureCount int
	}
	if err := q.Scan(&steps).Error; err != nil {
		return err
	}
	for _, step := range steps {
		a := ReconcileAttempt{WorkflowID: step.InstallWorkflowID, StepID: step.ID, Name: step.Name, CreatedAt: step.CreatedAt, Status: string(step.Status.Status), Automatic: step.Status.Metadata["retry_type"] == "auto"}
		a.FailureCount = step.FailureCount
		a.GroupIdx, a.GroupRetryIdx = step.GroupIdx, step.GroupRetryIdx
		if id := step.Metadata[ReconcileResourceStepMetadataKey]; id != nil {
			a.ResourceID = *id
		}
		for _, st := range append(step.Status.History, step.Status) {
			if st.Status == app.StatusError || st.Status == app.StatusFailedPendingRetry {
				a.Failed = !a.Automatic
				if st.CompositeError != nil && st.CompositeError.Message != "" {
					a.Failure = st.CompositeError.Message
				} else if a.Failure == "" {
					a.Failure = st.StatusHumanDescription
				}
			}
		}
		run := byID[step.InstallWorkflowID]
		run.Attempts = append(run.Attempts, a)
	}
	return nil
}

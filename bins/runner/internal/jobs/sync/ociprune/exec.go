package ociprune

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"go.uber.org/zap"

	"github.com/nuonco/nuon/sdks/nuon-runner-go/models"

	plantypes "github.com/nuonco/nuon/pkg/plans/types"
	pkgctx "github.com/nuonco/nuon/pkg/runner/ctx"
	"github.com/nuonco/nuon/pkg/runner/oci/prune"
)

type Outcome string

const (
	OutcomeDryRun           Outcome = "dry_run"
	OutcomePruned           Outcome = "pruned"
	OutcomePartial          Outcome = "partial"
	OutcomePermissionDenied Outcome = "permission_denied"
)

type Result struct {
	Outcome      Outcome                  `json:"outcome"`
	DryRun       bool                     `json:"dry_run"`
	Message      string                   `json:"message,omitempty"`
	Manifests    int                      `json:"manifests"`
	Kept         int                      `json:"kept"`
	Candidates   int                      `json:"candidates"`
	Truncated    bool                     `json:"truncated"`
	Planned      []prune.Deletion         `json:"planned,omitempty"`
	Deleted      []string                 `json:"deleted,omitempty"`
	Failures     []prune.DeleteFailure    `json:"failures,omitempty"`
	Skipped      []string                 `json:"skipped,omitempty"`
	KeptByReason map[prune.KeepReason]int `json:"kept_by_reason,omitempty"`
}

func (h *handler) Exec(ctx context.Context, job *models.AppRunnerJob, jobExecution *models.AppRunnerJobExecution) error {
	l, err := pkgctx.Logger(ctx)
	if err != nil {
		return err
	}
	plan := h.state.plan

	type target struct {
		repo      registry
		spec      plantypes.PruneOCIRepository
		manifests []prune.Manifest
		decision  *prune.Decision
	}
	var targets []*target
	for _, spec := range plan.Targets() {
		repo, err := h.openRegistry(ctx, spec.Registry)
		if err != nil {
			h.writeErrorResult(ctx, "connect to registry", err)
			return err
		}
		manifests, err := repo.ListManifests(ctx)
		if errors.Is(err, prune.ErrPermissionDenied) {
			return h.finish(ctx, job, jobExecution, &Result{
				Outcome: OutcomePermissionDenied,
				DryRun:  plan.DryRun,
				Message: err.Error(),
			})
		}
		if err != nil {
			h.writeErrorResult(ctx, "list registry", err)
			return err
		}
		l.Info("listed registry", zap.String("repository", repo.RepositoryURL()), zap.Int("manifests", len(manifests)))
		targets = append(targets, &target{repo: repo, spec: spec, manifests: manifests})
	}

	urls := make([]string, 0, len(targets))
	for _, t := range targets {
		urls = append(urls, t.repo.RepositoryURL())
	}
	inUse, err := h.scanCluster(ctx, plan.ClusterInfo, urls)
	if err != nil {
		h.writeErrorResult(ctx, "scan cluster", err)
		return err
	}

	res := &Result{
		Outcome:      OutcomeDryRun,
		DryRun:       plan.DryRun,
		KeptByReason: map[prune.KeepReason]int{},
	}
	budget := plan.MaxDeletes
	now := time.Now()
	for _, t := range targets {
		url := t.repo.RepositoryURL()
		used := inUse[url]
		if used == nil {
			used = &prune.InUse{}
		}
		l.Info("scanned cluster", zap.String("repository", url), zap.Int("tags_in_use", len(used.Tags)), zap.Int("digests_in_use", len(used.Digests)))

		t.decision = prune.Decide(prune.Input{
			Manifests:    t.manifests,
			OwnedTags:    t.spec.OwnedTags,
			KeepTags:     t.spec.KeepTags,
			InUseTags:    used.Tags,
			InUseDigests: used.Digests,
			GracePeriod:  time.Duration(plan.GracePeriodSeconds) * time.Second,
			Now:          now,
			MaxDeletes:   budget,
		})
		for _, batch := range t.decision.Batches {
			for i := range batch {
				batch[i].Repository = url
			}
		}
		planned := t.decision.Deletions()
		budget -= len(planned)

		res.Manifests += len(t.manifests)
		res.Kept += len(t.decision.Kept)
		res.Candidates += t.decision.Total
		res.Truncated = res.Truncated || t.decision.Truncated
		res.Planned = append(res.Planned, planned...)
		for _, reason := range t.decision.Kept {
			res.KeptByReason[reason]++
		}
	}
	for _, d := range res.Planned {
		l.Info("prune candidate", zap.String("repository", d.Repository), zap.String("digest", d.Digest), zap.Strings("tags", d.Tags), zap.Bool("dry_run", plan.DryRun))
	}

	if plan.DryRun {
		return h.finish(ctx, job, jobExecution, res)
	}

	res.Outcome = OutcomePruned
	for _, t := range targets {
		url := t.repo.RepositoryURL()
		blocked := map[string]bool{}
		for _, planned := range t.decision.Batches {
			var batch []prune.Deletion
			for _, d := range planned {
				if anyIn(d.After, blocked) {
					blocked[d.Digest] = true
					res.Skipped = append(res.Skipped, d.Digest)
					continue
				}
				batch = append(batch, d)
			}
			if len(batch) == 0 {
				continue
			}
			deleted, failures, err := t.repo.Delete(ctx, batch)
			res.Deleted = append(res.Deleted, deleted...)
			for _, f := range failures {
				f.Repository = url
				res.Failures = append(res.Failures, f)
				blocked[f.Digest] = true
			}
			if errors.Is(err, prune.ErrPermissionDenied) {
				res.Outcome = OutcomePermissionDenied
				res.Message = err.Error()
				return h.finish(ctx, job, jobExecution, res)
			}
			if err != nil {
				res.Outcome = OutcomePartial
				res.Message = err.Error()
				l.Warn("registry prune stopped early", zap.String("repository", url), zap.Error(err), zap.Int("deleted", len(res.Deleted)))
				return h.finish(ctx, job, jobExecution, res)
			}
		}
	}
	if len(res.Failures) > 0 {
		res.Outcome = OutcomePartial
	}
	l.Info("pruned registry", zap.Int("deleted", len(res.Deleted)), zap.Int("failures", len(res.Failures)), zap.Int("skipped", len(res.Skipped)))

	return h.finish(ctx, job, jobExecution, res)
}

func (h *handler) finish(ctx context.Context, job *models.AppRunnerJob, jobExecution *models.AppRunnerJobExecution, res *Result) error {
	h.state.result = res

	contents, err := json.Marshal(res)
	if err != nil {
		return err
	}
	if _, err := h.apiClient.CreateJobExecutionResult(ctx, job.ID, jobExecution.ID, &models.ServiceCreateRunnerJobExecutionResultRequest{
		Success:  true,
		Contents: string(contents),
	}); err != nil {
		h.errRecorder.Record("write job execution result", err)
	}
	return nil
}

func anyIn(digests []string, set map[string]bool) bool {
	for _, d := range digests {
		if set[d] {
			return true
		}
	}
	return false
}

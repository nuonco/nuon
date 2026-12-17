import { isPreviewBranchRun } from '@/components/branches/shared/preview-run-utils'
import type { TInstallWorkflow } from '@/types'
import type { TTrackGroup } from './RolloutTrack'
import { commitUrl, resolveRunSource, type TRunSource } from './run-source'

export type TGroupCurrentRun =
  | 'Mixed'
  | 'Unavailable'
  | {
      runHref?: string
      source: TRunSource
      sha?: string
      shaUrl?: string
      message?: string
      author?: string
      createdAt?: string
    }

export function groupCurrentRuns(
  groups: TTrackGroup[],
  workflows: TInstallWorkflow[],
  basePath: string,
  repoSlug?: string
) {
  const byConfig = new Map<string, TGroupCurrentRun>()
  for (const workflow of workflows) {
    if (workflow.plan_only) continue
    for (const run of workflow.app_branch_runs ?? []) {
      const id = run.app_config_id
      if (!id || run.no_config_changes || isPreviewBranchRun(run)) continue
      if (byConfig.has(id)) {
        byConfig.set(id, 'Unavailable')
        continue
      }
      const commit = run.vcs_connection_commit
      const sha = commit?.sha || run.head_sha || run.metadata?.head_sha
      byConfig.set(id, {
        runHref: workflow.id ? `${basePath}/runs/${workflow.id}` : undefined,
        source: resolveRunSource(run, repoSlug),
        sha,
        shaUrl: commitUrl(repoSlug, sha),
        message: commit?.message,
        author: commit?.author_name,
        createdAt: commit?.created_at || run.created_at || workflow.created_at,
      })
    }
  }

  const current: Record<string, TGroupCurrentRun> = {}
  for (const { id, installs, plannedCount } of groups) {
    const ids = new Set(installs.map((install) => install.appliedConfigId))
    if (ids.has(undefined) || (plannedCount ?? 0) > installs.length) {
      current[id] = 'Unavailable'
    } else if (ids.size > 1) {
      current[id] = 'Mixed'
    } else if (installs.length) {
      current[id] = byConfig.get(installs[0].appliedConfigId!) ?? 'Unavailable'
    }
  }
  return current
}

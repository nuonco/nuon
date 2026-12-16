import type { TAppBranchRun, TInstallWorkflow } from '@/types'
import { previewRunStatus } from './map-pull-request'

export type TPreviewRunState =
  | 'running'
  | 'queued'
  | 'succeeded'
  | 'failed'
  | 'cancelled'

export type TPreviewRunCounts = {
  running: number
  queued: number
  outdated: number
}

export const sameSha = (left?: string, right?: string) => {
  if (!left || !right) return true
  const a = left.toLowerCase()
  const b = right.toLowerCase()
  return a === b || a.startsWith(b) || b.startsWith(a)
}

export const workflowBranchRun = (workflow?: TInstallWorkflow) =>
  workflow?.app_branch_runs?.[0] as TAppBranchRun | undefined

export const workflowSha = (workflow?: TInstallWorkflow) => {
  const run = workflowBranchRun(workflow)
  return (
    run?.vcs_connection_commit?.sha ||
    run?.head_sha ||
    run?.metadata?.head_sha ||
    ''
  )
}

export const previewRunState = (
  workflow: TInstallWorkflow
): TPreviewRunState => {
  const status = previewRunStatus(
    workflow.status?.status || workflowBranchRun(workflow)?.status
  )
  if (status === 'failed') return 'failed'
  if (status === 'cancelled') return 'cancelled'
  if (status === 'success' || workflow.finished) return 'succeeded'
  if (status === 'running' || workflow.started_at) return 'running'
  return 'queued'
}

export const isActivePreviewRun = (workflow: TInstallWorkflow) => {
  const state = previewRunState(workflow)
  return state === 'running' || state === 'queued'
}

export const isOutdatedPreviewRun = (
  workflow: TInstallWorkflow,
  headSha?: string
) => {
  const sha = workflowSha(workflow)
  return !!headSha && !!sha && !sameSha(headSha, sha)
}

export const countPreviewRuns = (
  workflows: TInstallWorkflow[],
  headSha?: string
): TPreviewRunCounts =>
  workflows.reduce<TPreviewRunCounts>(
    (counts, workflow) => {
      const state = previewRunState(workflow)
      if (state === 'running') counts.running += 1
      if (state === 'queued') counts.queued += 1
      if (
        (state === 'running' || state === 'queued') &&
        isOutdatedPreviewRun(workflow, headSha)
      ) {
        counts.outdated += 1
      }
      return counts
    },
    { running: 0, queued: 0, outdated: 0 }
  )

export const previewRunStateLabel: Record<TPreviewRunState, string> = {
  running: 'Running',
  queued: 'Queued',
  succeeded: 'Succeeded',
  failed: 'Failed',
  cancelled: 'Cancelled',
}

export const previewRunCountsLabel = ({
  running,
  queued,
}: TPreviewRunCounts) =>
  [running ? `${running} running` : '', queued ? `${queued} queued` : '']
    .filter(Boolean)
    .join(' · ')

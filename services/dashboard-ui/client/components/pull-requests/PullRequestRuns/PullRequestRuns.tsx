import { Badge } from '@/components/common/Badge'
import { EmptyState } from '@/components/common/EmptyState'
import { WorkflowTimelineComponent as WorkflowTimeline } from '@/components/workflows/WorkflowTimeline'
import type { TInstallWorkflow } from '@/types'
import {
  isActivePreviewRun,
  isOutdatedPreviewRun,
  previewRunState,
} from '../preview-run-state'

export interface IPullRequestRuns {
  workflows: TInstallWorkflow[]
  headSha?: string
  orgId: string
  pullRequestPath: string
  isLoading?: boolean
}

const PAGINATION = { hasNext: false, offset: 0, limit: 100 }

export const PullRequestRuns = ({
  workflows,
  headSha,
  orgId,
  pullRequestPath,
  isLoading = false,
}: IPullRequestRuns) => {
  const getWorkflowHref = (workflow: TInstallWorkflow) =>
    `${pullRequestPath}/runs/${workflow.id}`
  const renderTitleAddon = (workflow: TInstallWorkflow) => (
    <>
      {previewRunState(workflow) === 'queued' ? (
        <Badge size="sm" theme="brand">
          Queued
        </Badge>
      ) : null}
      {isActivePreviewRun(workflow) &&
      isOutdatedPreviewRun(workflow, headSha) ? (
        <Badge size="sm" theme="warn">
          Outdated
        </Badge>
      ) : null}
    </>
  )

  if (isLoading) {
    return (
      <WorkflowTimeline
        workflows={[]}
        pagination={PAGINATION}
        orgId={orgId}
        isLoading
      />
    )
  }

  if (workflows.length === 0) {
    return (
      <EmptyState
        variant="history"
        emptyTitle="No preview runs yet"
        emptyMessage="A run starts when this pull request is opened or pushed to."
      />
    )
  }

  return (
    <WorkflowTimeline
      workflows={workflows}
      pagination={PAGINATION}
      orgId={orgId}
      getWorkflowHref={getWorkflowHref}
      renderTitleAddon={renderTitleAddon}
    />
  )
}

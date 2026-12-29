import { Button } from '@/components/common/Button'
import { Icon } from '@/components/common/Icon'
import { Loading } from '@/components/common/Loading'
import { InstallActionRunTimeline } from '@/components/actions/InstallActionRunTimeline/InstallActionRunTimeline'
import { WorkflowPanelLink } from '@/components/workflows/InstallWorkflowPanel'
import type { TInstallActionRun } from '@/types'

export interface IActionRunHistory {
  actionId: string
  basePath?: string
  hasNext: boolean
  isLoading: boolean
  name: string
  offset: number
  onNext: () => void
  onPrevious: () => void
  runs: TInstallActionRun[]
}

export const ActionRunHistory = ({
  actionId,
  basePath,
  hasNext,
  isLoading,
  name,
  offset,
  onNext,
  onPrevious,
  runs,
}: IActionRunHistory) => {
  if (isLoading && runs.length === 0) return <Loading />

  return (
    <div className="flex flex-col gap-4">
      <InstallActionRunTimeline
        actionId={actionId}
        actionName={name}
        basePath={basePath}
        pagination={{ hasNext: false, offset: 0, limit: 10 }}
        renderTitle={(run) => {
          const workflowId = run.workflow_id || run.install_workflow_id
          if (!workflowId) return <span>{name} run</span>
          return (
            <WorkflowPanelLink variant="inline" workflowId={workflowId}>
              {name} run
            </WorkflowPanelLink>
          )
        }}
        runs={runs}
      />
      {offset > 0 || hasNext ? (
        <div className="flex items-center justify-center gap-3">
          <Button
            disabled={offset === 0}
            onClick={onPrevious}
            size="sm"
            variant="secondary"
          >
            <Icon variant="CaretLeftIcon" />
            Previous
          </Button>
          <Button
            disabled={!hasNext}
            onClick={onNext}
            size="sm"
            variant="secondary"
          >
            Next
            <Icon variant="CaretRightIcon" />
          </Button>
        </div>
      ) : null}
    </div>
  )
}

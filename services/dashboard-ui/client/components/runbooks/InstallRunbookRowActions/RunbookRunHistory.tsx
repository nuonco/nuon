import { Loading } from '@/components/common/Loading'
import { RunbookRunTimeline } from '@/components/runbooks/RunbookRunTimeline/RunbookRunTimeline'
import { WorkflowPanelLink } from '@/components/workflows/InstallWorkflowPanel'
import type { TInstallRunbookRun } from '@/lib/ctl-api/installs/runbooks'

export interface IRunbookRunHistory {
  basePath?: string
  isLoading: boolean
  runbookName: string
  runs: TInstallRunbookRun[]
}

export const RunbookRunHistory = ({
  basePath,
  isLoading,
  runbookName,
  runs,
}: IRunbookRunHistory) => {
  if (isLoading && runs.length === 0) return <Loading />

  return (
    <RunbookRunTimeline
      basePath={basePath}
      renderTitle={(run) => {
        const workflowId = run.install_workflow_id ?? run.install_workflow?.id
        if (!workflowId) return <span>{runbookName} run</span>
        return (
          <WorkflowPanelLink variant="inline" workflowId={workflowId}>
            {runbookName} run
          </WorkflowPanelLink>
        )
      }}
      runbookName={runbookName}
      runs={runs}
    />
  )
}

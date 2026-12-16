import { useCallback } from 'react'
import { useParams } from 'react-router'
import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { Button } from '@/components/common/Button'
import { Icon } from '@/components/common/Icon'
import type { IPanel } from '@/components/surfaces/Panel'
import { useNewAppIA } from '@/hooks/use-new-app-ia'
import { useOrg } from '@/hooks/use-org'
import { usePanelDeepLinks } from '@/hooks/use-panel-deep-links'
import { useReplaceSearchParams } from '@/hooks/use-replace-search-params'
import { withPanelKey, withoutPanelKey } from '@/providers/surfaces-provider'
import { getBranchWorkflowRun } from '@/lib'
import { getRunTitle } from '@/components/branches/shared/run-title'
import { WorkflowRunPanel } from './WorkflowRunPanel'
import {
  filterWorkflowPanelSteps,
  useWorkflowRunSteps,
} from './use-workflow-run-steps'

interface IWorkflowRunPanelContainer extends IPanel {
  onClose: () => void
  runId?: string
}

export { filterWorkflowPanelSteps }

export const WorkflowRunPanelContainer = ({
  onClose,
  runId: runIdProp,
  ...props
}: IWorkflowRunPanelContainer) => {
  const params = useParams()
  const { org } = useOrg()
  const orgId = org?.id ?? (params.orgId as string)
  const appId = params.appId as string
  const branchId = params.branchId as string
  const runId = runIdProp ?? (params.runId as string)

  const { data: run, isLoading } = useQuery({
    placeholderData: keepPreviousData,
    queryKey: ['branch-run', orgId, appId, branchId, runId],
    queryFn: () => getBranchWorkflowRun({ orgId, appId, branchId, runId }),
    enabled: !!orgId && !!appId && !!branchId && !!runId,
    refetchInterval: 5000,
  })

  const stepsState = useWorkflowRunSteps(run)
  const branchRun = run?.app_branch_runs?.at(0)

  return (
    <WorkflowRunPanel
      {...props}
      onClose={onClose}
      isLoading={isLoading}
      steps={stepsState.steps}
      selectedStep={stepsState.selectedStep}
      activeStep={stepsState.activeStep}
      onSelectStep={stepsState.onSelectStep}
      onJumpToActive={stepsState.onJumpToActive}
      appBranchId={branchId}
      appBranchRunId={branchRun?.id}
      stepDetailRef={stepsState.stepDetailRef}
      runTitle={getRunTitle(run)}
      status={run?.status?.status || 'unknown'}
    />
  )
}

export const workflowRunPanelKey = (runId: string) => `run-${runId}`

export const parseWorkflowRunPanelKey = (key: string) => {
  const match = /^run-([a-z0-9]+)$/.exec(key)
  return match?.[1] ?? null
}

export const useOpenWorkflowRunPanel = () => {
  const replaceSearch = useReplaceSearchParams()
  return useCallback(
    (runId: string, stepId?: string) => {
      replaceSearch((next) => {
        for (const key of next.getAll('panel')) {
          if (parseWorkflowRunPanelKey(key)) withoutPanelKey(next, key)
        }
        withPanelKey(next, workflowRunPanelKey(runId))
        if (stepId) next.set('step', stepId)
        else next.delete('step')
      })
    },
    [replaceSearch]
  )
}

const useWorkflowRunPanelLinks = (runIdFilter: string | null | false) => {
  usePanelDeepLinks((key) => {
    if (runIdFilter === false) return null
    const runId = parseWorkflowRunPanelKey(key)
    if (!runId || (runIdFilter && runId !== runIdFilter)) return null
    return (
      <WorkflowRunPanelContainer
        runId={runId}
        panelKey={key}
        onClose={() => {}}
      />
    )
  })
}

export const WorkflowRunPanelHost = () => {
  useWorkflowRunPanelLinks(null)
  return null
}

export const WorkflowRunPanelButton = ({ runId }: { runId: string }) => {
  const hasNewAppIA = useNewAppIA()
  const openWorkflowRunPanel = useOpenWorkflowRunPanel()
  useWorkflowRunPanelLinks(hasNewAppIA ? false : runId)

  const openPanel = () => openWorkflowRunPanel(runId)

  return (
    <Button variant="secondary" onClick={openPanel}>
      <Icon variant="ListChecksIcon" size={16} />
      Workflow steps
    </Button>
  )
}

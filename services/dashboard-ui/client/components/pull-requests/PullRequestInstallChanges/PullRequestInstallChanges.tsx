import { PlanInstallChanges } from '@/components/branches/PlanInstallChanges'
import type { TInstallWorkflow, TInstallWorkflowStep } from '@/types'
import { runMode } from '../preview-run-info'
import { workflowBranchRun } from '../preview-run-state'
import { PullRequestConfigChanges } from '../PullRequestConfigChanges'

export const previewPlanStep = (steps: TInstallWorkflowStep[] = []) =>
  steps.find((step) => {
    const name = step.name?.toLowerCase() ?? ''
    return (
      name === 'plan preview install' || name.startsWith('plan install group:')
    )
  })

interface IPullRequestInstallChanges {
  workflow?: TInstallWorkflow
  branchId: string
}

export const PullRequestInstallChanges = ({
  workflow,
  branchId,
}: IPullRequestInstallChanges) => {
  const run = workflowBranchRun(workflow)
  const mode = runMode(run)
  const planStep = previewPlanStep(workflow?.steps)
  const branchRunId = run?.id

  if (
    planStep &&
    mode !== 'build-only' &&
    mode !== 'none' &&
    (run?.preview?.install_id ||
      run?.preview?.resolved_preview_config?.install_id ||
      run?.preview?.install_name ||
      run?.preview?.resolved_preview_config?.install_name)
  ) {
    return <PlanInstallChanges step={planStep} />
  }

  if (!branchRunId) return null

  return (
    <PullRequestConfigChanges
      branchId={branchId}
      appBranchRunId={branchRunId}
    />
  )
}

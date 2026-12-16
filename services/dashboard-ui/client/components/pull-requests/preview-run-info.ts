import {
  getStepDisplayStatus,
  stepStatusCategory,
} from '@/components/branches/shared/step-status'
import {
  buildOverviewLoadingStages,
  preRolloutCompositeError,
  type TPreviewProgress,
} from '@/components/branches/BranchOverview/overview-loading'
import type {
  TAppBranchRun,
  TAppBranchRunPreviewMode,
  TCompositeError,
  TInstallWorkflow,
  TInstallWorkflowStep,
} from '@/types'
import { workflowBranchRun, workflowSha } from './preview-run-state'

export const runMode = (
  run?: TAppBranchRun
): TAppBranchRunPreviewMode | undefined =>
  run?.preview?.mode ?? run?.preview?.resolved_preview_config?.mode

export const runInstall = (run?: TAppBranchRun) =>
  run?.preview?.install_name ||
  run?.preview?.resolved_preview_config?.install_name

export const isOneOffRun = (run?: TAppBranchRun) =>
  !!(
    run?.preview?.override_preview_config?.mode ||
    run?.preview?.override_preview_config?.install_id
  )

export const trackMode = (mode?: TAppBranchRunPreviewMode): TPreviewProgress =>
  mode === 'apply' ? 'apply' : mode === 'plan-only' ? 'plan-only' : 'build-only'

export const previewRunFailure = (
  steps: TInstallWorkflowStep[],
  runError?: TCompositeError
): TCompositeError | undefined => {
  const fromStages = preRolloutCompositeError(steps, runError)
  if (fromStages) return fromStages
  const failed = steps.find(
    (step) => stepStatusCategory(getStepDisplayStatus(step)) === 'error'
  )
  if (!failed) return undefined
  return (
    failed.status?.composite_error ??
    (failed.status?.status_human_description
      ? { message: failed.status.status_human_description, severity: 'error' }
      : undefined)
  )
}

export const previewRunInfo = (workflow?: TInstallWorkflow) => {
  const run = workflowBranchRun(workflow)
  const steps = workflow?.steps ?? []
  const mode = runMode(run)
  const sha = workflowSha(workflow)
  return {
    run,
    steps,
    mode,
    sha,
    install: runInstall(run),
    oneOff: isOneOffRun(run),
    stages: workflow
      ? buildOverviewLoadingStages({ steps, sha, previewMode: trackMode(mode) })
      : [],
    failure: workflow
      ? previewRunFailure(steps, run?.composite_error)
      : undefined,
  }
}

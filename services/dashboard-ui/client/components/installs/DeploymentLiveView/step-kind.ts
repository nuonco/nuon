import type { TWorkflowStep } from '@/types'

export type TLiveStepKind = 'logs' | 'details' | 'summary'

const LOG_TARGETS = new Set([
  'install_deploys',
  'install_sandbox_runs',
  'install_action_workflow_runs',
  'install_workflow_steps',
])

const DETAIL_TARGETS = new Set([
  'install_stack_versions',
  'runners',
  'install_components',
  'app_branches',
])

const ATTENTION_STATUSES = new Set([
  'approval-awaiting',
  'approval-denied',
  'failed-pending-retry',
  'error',
])

export const liveStepKind = (
  step: TWorkflowStep,
  hasStaticLogs = false
): TLiveStepKind => {
  if (hasStaticLogs || step.log_stream?.id) return 'logs'
  const target = step.step_target_type ?? ''
  if (LOG_TARGETS.has(target)) return 'logs'
  if (DETAIL_TARGETS.has(target)) return 'details'
  return 'summary'
}

export const needsAttention = (step: TWorkflowStep) =>
  ATTENTION_STATUSES.has(step.status?.status ?? '')

export const isExpandable = (kind: TLiveStepKind, step: TWorkflowStep) =>
  kind !== 'summary' || needsAttention(step)

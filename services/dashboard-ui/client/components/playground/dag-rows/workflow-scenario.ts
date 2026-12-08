import type { TDagState } from './DagRows'

export type TStepStatus = 'pending' | 'in-progress' | 'success' | 'error'

export type TWorkflowVariant =
  | 'provision'
  | 'provision-failed'
  | 'provision-running'

export interface IStepDef {
  id: string
  name: string
  parents: string[]
  start: number
  end?: number
  status: TStepStatus
}

interface ITimedStep {
  name: string
  seconds: number
}

const PROVISION_STEPS: ITimedStep[] = [
  { name: 'generate install state', seconds: 4 },
  { name: 'provision runner service account', seconds: 12 },
  { name: 'generate install stack', seconds: 9 },
  { name: 'await install stack', seconds: 186 },
  { name: 'runner healthy', seconds: 38 },
  { name: 'provision sandbox plan', seconds: 41 },
  { name: 'provision sandbox apply plan', seconds: 212 },
  { name: 'sync secrets', seconds: 6 },
  { name: 'provision sandbox dns if enabled', seconds: 18 },
  { name: 'runner healthy', seconds: 31 },
  { name: 'sync and plan api', seconds: 52 },
  { name: 'apply api', seconds: 97 },
  { name: 'sync and plan worker', seconds: 44 },
  { name: 'apply worker', seconds: 83 },
]

const STATUS_AT: Record<TWorkflowVariant, (index: number) => TStepStatus> = {
  provision: () => 'success',
  'provision-failed': (index) =>
    index < 6 ? 'success' : index === 6 ? 'error' : 'pending',
  'provision-running': (index) =>
    index < 10 ? 'success' : index === 10 ? 'in-progress' : 'pending',
}

export const workflowSteps = (variant: TWorkflowVariant): IStepDef[] => {
  let cursor = 0
  return PROVISION_STEPS.map((step, index) => {
    const status = STATUS_AT[variant](index)
    const start = cursor
    cursor += step.seconds
    return {
      id: `step-${index + 1}`,
      name: step.name,
      parents: index === 0 ? [] : [`step-${index}`],
      start,
      end: status === 'success' || status === 'error' ? cursor : undefined,
      status,
    }
  })
}

export const scenarioTotal = PROVISION_STEPS.reduce(
  (sum, step) => sum + step.seconds,
  0
)

export const finishedAt = (variant: TWorkflowVariant) => {
  const marker = workflowSteps(variant).find(
    (step) => step.status === 'in-progress' || step.status === 'error'
  )
  if (!marker) return scenarioTotal
  return marker.end ?? marker.start + 20
}

export const stepStateAt = (step: IStepDef, t: number): TDagState => {
  if (step.status === 'pending' || t < step.start) return 'pending'
  if (step.end === undefined || t < step.end) return 'running'
  return step.status === 'error' ? 'failed' : 'done'
}

export const stepBarAt = (step: IStepDef, t: number) => {
  if (step.status === 'pending' || t < step.start) return undefined
  return {
    start: step.start,
    end: step.end === undefined ? undefined : Math.min(step.end, t),
  }
}

import type {
  TInstallDeploymentSummariesResponse,
  TReconcileHistory,
} from '@/types'
import { changeKinds } from './history-changes'

export function mergeHistory(
  cyclePages: TReconcileHistory[],
  workflowPages: TInstallDeploymentSummariesResponse[],
  filter?: string
) {
  const cycles = cyclePages.flatMap((page) => page.runs ?? [])
  const workflows = workflowPages.flatMap((page) => page.deployments)
  if (filter === 'workflow') return { events: workflows, next: 'workflows' }
  if (filter)
    return {
      events: cycles.filter((run) => changeKinds(run).has(filter)),
      next: 'cycles',
    }

  // Only show the time range covered by both cursors, so loading more always appends.
  const cycleFloor = cyclePages.at(-1)?.next
    ? Date.parse(cycles.at(-1)!.created_at!)
    : -Infinity
  const workflowFloor = workflowPages.at(-1)?.next_cursor
    ? Date.parse(workflows.at(-1)!.created_at)
    : -Infinity
  const floor = Math.max(cycleFloor, workflowFloor)
  const events = [...cycles, ...workflows]
    .filter((event) => Date.parse(event.created_at!) >= floor)
    .sort((a, b) => Date.parse(b.created_at!) - Date.parse(a.created_at!))
  return { events, next: workflowFloor > cycleFloor ? 'workflows' : 'cycles' }
}

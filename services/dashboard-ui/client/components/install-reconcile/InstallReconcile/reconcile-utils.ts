import type { TInstallReconcileResource } from '@/types'

export type TReconcileStage = {
  stage: number
  resources: TInstallReconcileResource[]
}

export const reconcileStages = (
  resources: TInstallReconcileResource[] = []
): TReconcileStage[] => {
  const byStage = new Map<number, TInstallReconcileResource[]>()
  for (const resource of resources) {
    const stage = resource.stage ?? 1
    byStage.set(stage, [...(byStage.get(stage) ?? []), resource])
  }
  return [...byStage.entries()]
    .sort(([a], [b]) => a - b)
    .map(([stage, resources]) => ({ stage, resources }))
}

export const reconcileScope = (
  resources: TInstallReconcileResource[] = [],
  fromStage: number
) =>
  resources.filter(
    (resource) => (resource.stage ?? 1) >= fromStage && resource.needs_reconcile
  )

export const stageLabel = (stage: TReconcileStage) =>
  stage.resources.every((resource) => resource.kind === 'sandbox')
    ? `Stage ${stage.stage} · Sandbox`
    : `Stage ${stage.stage}`

// Job-style action components are named `action_*` by app-template convention,
// or typed as jobs. Container image resources are the remaining external-image
// components. Both are hidden behind the page's show filters by default but
// still counted and reconciled.
export const isActionResource = (resource: TInstallReconcileResource) =>
  resource.component_type === 'job' || !!resource.name?.startsWith('action_')

export const isImageResource = (resource: TInstallReconcileResource) =>
  resource.kind === 'image' && !isActionResource(resource)

export const resourceHiddenByDefault = (resource: TInstallReconcileResource) =>
  isActionResource(resource) || isImageResource(resource)

const PHASES: Record<string, { status: string; text: string }> = {
  pending: { status: 'pending', text: 'Pending' },
  skipped: { status: 'noop', text: 'Skipped, already in sync' },
  reconciling: { status: 'in-progress', text: 'Reconciling' },
  'awaiting-approval': {
    status: 'awaiting-approval',
    text: 'Awaiting approval',
  },
  failed: { status: 'failed', text: 'Failed' },
  reconciled: { status: 'success', text: 'Reconciled' },
}

const CATEGORIES: Record<string, { status: string; text: string }> = {
  'in-sync': { status: 'success', text: 'In sync' },
  'changes-not-applied': { status: 'drifted', text: 'Changes not applied' },
  'state-drift-detected': { status: 'drifted', text: 'State drift detected' },
  disabled: { status: 'noop', text: 'Disabled' },
  'torn-down': { status: 'noop', text: 'Torn down' },
}

export const resourceState = (
  resource: TInstallReconcileResource,
  runActive?: boolean
) =>
  (runActive && resource.phase && PHASES[resource.phase]) ||
  (resource.phase === 'failed' || resource.phase === 'awaiting-approval'
    ? PHASES[resource.phase]
    : undefined) ||
  CATEGORIES[resource.category ?? ''] || {
    status: 'unknown',
    text: 'Not compared',
  }

export const DRIFT_CAUSES = [
  ['template-change', 'Template changed'],
  ['state-drift', 'State drift'],
  ['upstream-output-change', 'Upstream outputs changed'],
  ['inputs-change', 'Inputs changed'],
] as const

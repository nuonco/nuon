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

export const isOutOfConfigResource = (resource: TInstallReconcileResource) =>
  resource.kind !== 'sandbox' &&
  resource.category === 'unknown' &&
  !resource.expected_config_id

export const resourceHiddenByDefault = (resource: TInstallReconcileResource) =>
  isActionResource(resource) || isImageResource(resource)

export const isDriftedResource = (resource: TInstallReconcileResource) =>
  resource.category === 'changes-not-applied' ||
  resource.category === 'state-drift-detected'

export const DRIFT_TYPES = [
  {
    key: 'template-change',
    label: 'Template',
    theme: 'info',
    description:
      'Desired app configuration or build differs from the last applied deploy.',
  },
  {
    key: 'inputs-change',
    label: 'Inputs',
    theme: 'brand',
    description:
      'An install input used by this resource changed since the last applied deploy.',
  },
  {
    key: 'upstream-output-change',
    label: 'Outputs',
    theme: 'default',
    description:
      'An upstream dependency applied a newer output value that this resource consumes.',
  },
  {
    key: 'state-drift',
    label: 'State drift',
    theme: 'warn',
    description:
      'The latest drift scan found live cloud or cluster state differing from what was last applied.',
  },
] as const

export type TDriftTypeKey = (typeof DRIFT_TYPES)[number]['key']

export const driftTypesOf = (resource: TInstallReconcileResource) =>
  DRIFT_TYPES.filter(({ key }) => resource.drift_causes?.includes(key))

export const latestStateCheckedAt = (
  resources: TInstallReconcileResource[] = []
) => {
  let latest: string | undefined
  for (const resource of resources) {
    if (
      resource.state_checked_at &&
      (!latest || resource.state_checked_at > latest)
    ) {
      latest = resource.state_checked_at
    }
  }
  return latest
}

export const resourceHooksByTiming = (
  hooks: NonNullable<TInstallReconcileResource['hooks']> = []
) => ({
  pre: hooks.filter((hook) => hook.trigger?.startsWith('pre-')),
  post: hooks.filter((hook) => hook.trigger?.startsWith('post-')),
})

const PHASES: Record<string, { status: string; text: string }> = {
  pending: { status: 'pending', text: 'Pending' },
  skipped: { status: 'success', text: 'In sync' },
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

export const resourcePhase = (
  resource: TInstallReconcileResource,
  runActive?: boolean
) =>
  (runActive && resource.phase && PHASES[resource.phase]) ||
  (resource.phase === 'failed' || resource.phase === 'awaiting-approval'
    ? PHASES[resource.phase]
    : undefined)

export const resourceState = (
  resource: TInstallReconcileResource,
  runActive?: boolean
) =>
  resourcePhase(resource, runActive) ||
  CATEGORIES[resource.category ?? ''] || {
    status: 'unknown',
    text: 'Not compared',
  }

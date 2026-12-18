import { humanize } from '@/utils/string-utils'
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
    (resource) =>
      (resource.stage ?? 1) >= fromStage &&
      resource.needs_reconcile &&
      !resource.frozen_by?.length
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
    label: 'Configuration',
    theme: 'info',
    description:
      'The desired app configuration or build differs from the last applied deploy.',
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

const PHASE_LABELS: Record<string, { status: string; text: string }> = {
  skipped: { status: 'success', text: 'In sync' },
  reconciling: { status: 'in-progress', text: 'Reconciling' },
  reconciled: { status: 'success', text: 'Completed' },
  'not-applied': { status: 'noop', text: 'Skipped or discarded' },
}

const CATEGORY_STATUS: Record<string, string> = {
  'in-sync': 'success',
  'changes-not-applied': 'drifted',
  'state-drift-detected': 'drifted',
  disabled: 'noop',
  'torn-down': 'noop',
}

const phaseState = (phase: string) =>
  PHASE_LABELS[phase] ?? { status: phase, text: humanize(phase) }

export const resourcePhase = (
  resource: TInstallReconcileResource,
  runActive?: boolean
) =>
  (runActive &&
    resource.phase === 'skipped' &&
    resource.category !== 'in-sync' && { status: 'noop', text: 'Skipped' }) ||
  (runActive &&
    resource.phase === 'reconciled' &&
    resource.category !== 'in-sync' && {
      status: 'noop',
      text: 'Cycle step complete',
    }) ||
  (runActive && resource.phase && phaseState(resource.phase)) ||
  (resource.phase === 'failed' || resource.phase === 'awaiting-approval'
    ? phaseState(resource.phase)
    : undefined)

export const resourceState = (
  resource: TInstallReconcileResource,
  runActive?: boolean
) =>
  resourcePhase(resource, runActive) ||
  (resource.category && CATEGORY_STATUS[resource.category]
    ? {
        status: CATEGORY_STATUS[resource.category],
        text: humanize(resource.category),
      }
    : { status: 'unknown', text: 'Not compared' })

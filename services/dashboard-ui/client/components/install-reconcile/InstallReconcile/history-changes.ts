import type { TInstallReconcileRun } from '@/types'
import { humanize } from '@/utils/string-utils'
import { DRIFT_TYPES } from './reconcile-utils'

export const cycleStatus = (status?: string) =>
  status === 'failed-pending-retry'
    ? 'Awaiting retry'
    : status === 'approval-awaiting'
      ? 'Awaiting approval'
      : humanize(status || 'unknown')

export const outputPath = /^components\.([^.]+)\.outputs\.(.+)$/

export function cycleOutputDiff(
  paths: string[],
  changes?: NonNullable<TInstallReconcileRun['output_changes']>[string]
) {
  const before: string[] = []
  const after: string[] = []
  const namesOnly: string[] = []
  for (const path of paths) {
    const change = changes?.[path]
    const name = path.replace(outputPath, '$1.$2')
    if (
      change?.masked !== false ||
      change.old_present == null ||
      change.new_present == null ||
      (change.old_present && change.old === undefined) ||
      (change.new_present && change.new === undefined)
    ) {
      namesOnly.push(name)
      continue
    }
    if (change.old_present)
      before.push(`${name} = ${JSON.stringify(change.old)}`)
    if (change.new_present)
      after.push(`${name} = ${JSON.stringify(change.new)}`)
  }
  return { before: before.join('\n'), after: after.join('\n'), namesOnly }
}

export const cycleTrigger = (run: TInstallReconcileRun) => {
  switch (run.start_reason) {
    case 'operator-request':
      return 'Manual request'
    case 'restart':
      return 'Manual restart'
    case 'merged-follow-up':
      return 'Changes during the previous cycle'
    case 'continuous-enabled':
      return 'Continuous mode enabled'
    case 'full-recheck':
      return 'Full recheck'
    case 'notification':
      switch (run.drift_kind) {
        case 'inputs-change':
          return 'Inputs changed'
        case 'upstream-output-change':
          return 'Upstream outputs changed'
        case 'template-change':
          return 'Configuration changed'
        case 'state-drift':
          return 'State drift detected'
        default:
          return 'Change detected'
      }
    default:
      return run.trigger === 'manual'
        ? 'Manual request'
        : run.trigger === 'continuous'
          ? 'Continuous mode'
          : 'Trigger not recorded'
  }
}

export const changeKinds = (run: TInstallReconcileRun) => {
  const summary = run.change_summary
  const kinds = new Set(summary?.causes)
  for (const resource of run.evidence?.resources ?? []) {
    resource.causes?.forEach((cause) => kinds.add(cause))
    if (resource.input_names?.length) kinds.add('inputs-change')
    if (resource.output_names?.length) kinds.add('upstream-output-change')
  }
  for (const source of run.evidence?.sources ?? []) {
    if (source.kind === 'inputs') kinds.add('inputs-change')
    if (source.kind === 'app-config-version') kinds.add('template-change')
    if (source.kind === 'drift-step') kinds.add('state-drift')
  }
  if (run.drift_kind) kinds.add(run.drift_kind)
  if (summary?.source_counts?.inputs || summary?.input_names?.length)
    kinds.add('inputs-change')
  if (summary?.source_counts?.['app-config-version'])
    kinds.add('template-change')
  if (summary?.source_counts?.['drift-step']) kinds.add('state-drift')
  if (summary?.output_names?.length) kinds.add('upstream-output-change')
  return kinds
}

export const changeTitle = (run: TInstallReconcileRun) => {
  const kinds = changeKinds(run)
  const summary = run.change_summary
  if (kinds.size > 1 && !run.branch_run?.message) {
    const labels = DRIFT_TYPES.filter(({ key }) => kinds.has(key)).map(
      ({ label }, index) => (index ? label.toLowerCase() : label)
    )
    if (labels.length > 1) return labels.join(', ')
  }
  if (kinds.has('template-change'))
    return run.branch_run?.message?.split('\n')[0] || 'Configuration changed'
  if (kinds.has('inputs-change')) {
    const count = summary?.source_counts?.inputs
    return count && count > 1
      ? `${count}${summary?.sources_truncated ? '+' : ''} input revisions`
      : 'Inputs changed'
  }
  if (kinds.has('upstream-output-change')) return 'Upstream outputs changed'
  if (kinds.has('state-drift')) return 'State drift detected'
  if (
    run.start_reason === 'restart' ||
    (run.predecessor && run.trigger === 'manual')
  )
    return `Restarted from stage ${run.stage ?? 1}`
  if (run.start_reason === 'full-recheck') return 'Full recheck'
  if (run.start_reason === 'merged-follow-up')
    return 'Changes from the previous cycle'
  if (run.start_reason === 'continuous-enabled')
    return 'Continuous mode turned on'
  return run.stage && run.stage > 1
    ? `Stages ${run.stage} onward`
    : 'All stages'
}

const WORKFLOW_NAMES: Record<string, string> = {
  'template-change': 'Configuration drift reconciliation',
  'inputs-change': 'Input drift reconciliation',
  'upstream-output-change': 'Output drift reconciliation',
  'state-drift': 'State drift reconciliation',
}

export const workflowName = (run: TInstallReconcileRun) => {
  const kinds = [...changeKinds(run)].filter((kind) => WORKFLOW_NAMES[kind])
  if (kinds.length === 1) return WORKFLOW_NAMES[kinds[0]]
  return kinds.length ? 'Drift reconciliation' : 'Reconciliation'
}

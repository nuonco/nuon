export type TResource = {
  type: 'stack' | 'sandbox' | 'component'
  component_id?: string
  name: string
  total: number
  unknown: number
  unlinked: number
  distinct_runs: number
  runs: { run_id: string; app_config_id: string; count: number }[]
  remaining_count: number
}

export type TDistribution = { total_installs: number; resources: TResource[] }

export const resourceKey = (resource: TResource) =>
  resource.component_id ??
  (resource.type === 'component' ? resource.name : resource.type)

const colors = [
  'bg-blue-700',
  'bg-green-700',
  'bg-primary-600',
  'bg-orange-800',
]

export const distributionColumns = (resources: TResource[]) => {
  const counts = new Map<string, number>()
  for (const resource of resources) {
    for (const run of resource.runs ?? []) {
      counts.set(run.run_id, (counts.get(run.run_id) ?? 0) + run.count)
    }
  }
  // Keep each run the same color across rows, even when their rankings differ.
  const runs = [...counts]
    .sort((a, b) => b[1] - a[1])
    .map(([id], index) => ({
      id,
      color: colors[index] ?? 'bg-cool-grey-600',
      label: id,
    }))
  const missing = (
    [
      { id: 'unknown', label: 'Unknown', color: 'bg-dark-grey-700' },
      { id: 'unlinked', label: 'Unlinked', color: 'bg-orange-950' },
    ] as const
  ).filter(({ id }) => resources.some((r) => r[id] > 0))
  const other = { id: 'other', label: 'Other runs', color: 'bg-cool-grey-600' }
  const truncated = resources.some((r) => r.remaining_count > 0)
  return {
    heat: [...runs, ...(truncated ? [other] : []), ...missing],
    bars: [
      ...runs.slice(0, colors.length),
      ...(truncated || runs.length > colors.length ? [other] : []),
      ...missing,
    ],
  }
}

export type TColumn = ReturnType<typeof distributionColumns>['bars'][number]

export function buckets(resource: TResource, columns: TColumn[]) {
  const counts = new Map(
    (resource.runs ?? []).map((run) => [run.run_id, run.count])
  )
  counts.set('unknown', resource.unknown)
  counts.set('unlinked', resource.unlinked)
  const visible = new Set(columns.map((column) => column.id))
  let other = resource.remaining_count
  for (const [id, count] of counts) {
    if (!visible.has(id)) other += count
  }
  counts.set('other', other)
  return columns.map((column) => ({
    ...column,
    count: counts.get(column.id) ?? 0,
  }))
}

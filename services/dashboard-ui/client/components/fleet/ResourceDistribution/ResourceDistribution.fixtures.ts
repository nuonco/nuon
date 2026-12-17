import { resourceKey, type TResource } from './distribution'

function resource(
  type: TResource['type'],
  name: string,
  counts: number[],
  unknown = 0,
  unlinked = 0
): TResource {
  const runs = counts.map((count, index) => ({
    run_id: `R${42 - index}`,
    app_config_id: `cfg-${42 - index}`,
    count,
  }))
  return {
    type,
    name,
    component_id: type === 'component' ? `cmp-${name}` : undefined,
    total: counts.reduce((total, count) => total + count, unknown + unlinked),
    unknown,
    unlinked,
    distinct_runs: runs.length,
    runs,
    remaining_count: 0,
  }
}

const standard = [
  resource('stack', 'Stack', [100]),
  resource('sandbox', 'Sandbox', [99, 1]),
  resource('component', 'API', [95, 5]),
]

function fixture(resources: TResource[]) {
  const summary = resources.map((row) => ({
    ...row,
    runs: row.runs.slice(0, 5),
    remaining_count: row.runs
      .slice(5)
      .reduce((total, run) => total + run.count, 0),
  }))
  return {
    distribution: {
      total_installs: resources[0]?.total ?? 0,
      resources: summary,
    },
    details: (row: TResource) =>
      resources.find((full) => resourceKey(full) === resourceKey(row)),
  }
}

export const scenarios = {
  '4 runs': fixture([
    ...standard,
    resource('component', 'Worker', [30, 25, 25, 20]),
  ]),
  '12 runs': fixture([
    ...standard,
    resource('component', 'Worker', [30, 15, 10, 9, 8, 7, 6, 5, 4, 3, 2, 1]),
  ]),
  'Missing data': fixture([
    resource('stack', 'Stack', [], 100),
    resource('sandbox', 'Sandbox', [], 0, 100),
    resource('component', 'API', [95], 4, 1),
    resource('component', 'Worker', [30, 25, 15], 20, 10),
  ]),
  Empty: fixture([]),
}

export function matchingInstalls(resource: TResource, id: string) {
  const groups = [
    ...resource.runs.map((run) => ({ id: run.run_id, count: run.count })),
    { id: 'unknown', count: resource.unknown },
    { id: 'unlinked', count: resource.unlinked },
  ]
  let offset = 0
  for (const group of groups) {
    if (group.id === id)
      return Array.from(
        { length: group.count },
        (_, index) => `prod-${String(offset + index + 1).padStart(3, '0')}`
      )
    offset += group.count
  }
  return []
}

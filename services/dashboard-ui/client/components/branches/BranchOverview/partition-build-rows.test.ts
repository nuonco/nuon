import { describe, expect, test } from 'bun:test'
import { orderBuildRows, partitionBuildRows } from './partition-build-rows'
import type { TChangedBuildRow } from './changed-builds'

const api: TChangedBuildRow = { id: 'api', name: 'api', status: 'success' }
const cache: TChangedBuildRow = {
  id: 'cache',
  name: 'cache',
  status: 'success',
  kind: 'component',
}
const sandbox: TChangedBuildRow = {
  id: 'sandbox',
  name: 'Sandbox',
  status: 'success',
  kind: 'sandbox',
}
const stack: TChangedBuildRow = {
  id: 'stack',
  name: 'Stack template',
  status: 'success',
  kind: 'stack',
}

describe('partitionBuildRows', () => {
  test('splits stack, sandbox and component rows apart', () => {
    expect(partitionBuildRows([api, sandbox, stack, cache])).toEqual({
      stack,
      sandbox,
      components: [api, cache],
    })
  })

  test('treats rows without a kind as components', () => {
    expect(partitionBuildRows([api]).components).toEqual([api])
  })

  test('returns undefined stack and sandbox when absent', () => {
    const result = partitionBuildRows([api, cache])
    expect(result.stack).toBeUndefined()
    expect(result.sandbox).toBeUndefined()
  })

  test('preserves component order', () => {
    expect(partitionBuildRows([cache, sandbox, api]).components).toEqual([
      cache,
      api,
    ])
  })

  test('empty input yields nothing', () => {
    expect(partitionBuildRows([])).toEqual({
      stack: undefined,
      sandbox: undefined,
      components: [],
    })
  })

  test('reads component_type on preview rows that have no kind', () => {
    const rows = [
      { component_id: 'c1', component_type: 'external_image' },
      { component_id: 'sandbox', component_type: 'sandbox' },
      { component_id: 'stack', component_type: 'stack' },
    ]
    expect(partitionBuildRows(rows)).toEqual({
      stack: rows[2],
      sandbox: rows[1],
      components: [rows[0]],
    })
  })

  test('treats component_id sandbox with no type as the sandbox', () => {
    const rows = [{ component_id: 'sandbox' }, { component_id: 'c1' }]
    expect(partitionBuildRows(rows).sandbox).toBe(rows[0])
  })
})

describe('orderBuildRows', () => {
  test('puts the stack first, then the sandbox, then components in order', () => {
    expect(orderBuildRows([api, sandbox, cache, stack])).toEqual([
      stack,
      sandbox,
      api,
      cache,
    ])
  })

  test('skips the stack and sandbox when absent', () => {
    expect(orderBuildRows([api, cache])).toEqual([api, cache])
  })

  test('keeps a stack-only run', () => {
    expect(orderBuildRows([stack])).toEqual([stack])
  })

  test('works on preview rows that use component_type', () => {
    const rows = [
      { component_id: 'c1', component_type: 'helm_chart' },
      { component_id: 'stack', component_type: 'stack' },
      { component_id: 'sandbox', component_type: 'sandbox' },
    ]
    expect(orderBuildRows(rows)).toEqual([rows[1], rows[2], rows[0]])
  })

  test('empty input yields an empty list', () => {
    expect(orderBuildRows([])).toEqual([])
  })

  test('keeps every row when a run has several stack or sandbox rows', () => {
    const stack2 = { ...stack, id: 'stack-2' }
    const sandbox2 = { ...sandbox, id: 'sandbox-2' }
    expect(orderBuildRows([api, sandbox, stack2, sandbox2, stack])).toEqual([
      stack2,
      stack,
      sandbox,
      sandbox2,
      api,
    ])
  })
})

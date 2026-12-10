import { describe, expect, test } from 'bun:test'
import {
  appliedStackVersion,
  pendingStackVersion,
  stackVersionHistory,
  unchangedPendingStackVersion,
} from '@/lib/fixtures/plan-diffs/stack'
import { stackVersionDiff, stackVersionsToDiff } from './stack'

describe('stackVersionsToDiff', () => {
  test('pairs the newest pending version with the last applied one', () => {
    const { applied, pending } = stackVersionsToDiff(stackVersionHistory)

    expect(pending?.id).toBe(pendingStackVersion.id)
    expect(applied?.id).toBe(appliedStackVersion.id)
  })

  test('has no pending version when the newest is applied', () => {
    const { applied, pending } = stackVersionsToDiff(
      stackVersionHistory.slice(2)
    )

    expect(pending).toBeUndefined()
    expect(applied?.id).toBe(appliedStackVersion.id)
  })

  test('honors an explicit pending id', () => {
    const { applied, pending } = stackVersionsToDiff(
      stackVersionHistory,
      'isvexpired000aaa111bbb222'
    )

    expect(pending?.id).toBe('isvexpired000aaa111bbb222')
    expect(applied?.id).toBe(appliedStackVersion.id)
  })
})

describe('stackVersionDiff', () => {
  test('decodes the template and splits the tfvars envelope', () => {
    const result = stackVersionDiff({
      applied: appliedStackVersion,
      pending: pendingStackVersion,
    })

    expect(result.sections.map(({ id, operation }) => [id, operation])).toEqual(
      [
        ['template', 'update'],
        ['inputs-tfvars', 'update'],
        ['provider-tfvars', 'no-op'],
        ['secrets-tfvars', 'no-op'],
      ]
    )
    expect(result.sections[0]?.language).toBe('json')
    expect(result.sections[0]?.after).toContain('"t3a.large"')
    expect(result.sections[2]?.after).toBe('')
    expect(result.summary).toMatchObject({ update: 2, 'no-op': 2 })
  })

  test('marks every section as created on a first deploy', () => {
    const result = stackVersionDiff({ pending: pendingStackVersion })

    expect(
      result.sections.every(({ operation }) => operation === 'create')
    ).toBe(true)
    expect(result.description).toBeDefined()
  })

  test('reports no-op when nothing changed', () => {
    const result = stackVersionDiff({
      applied: appliedStackVersion,
      pending: unchangedPendingStackVersion,
    })

    expect(
      result.sections.every(({ operation }) => operation === 'no-op')
    ).toBe(true)
  })
})

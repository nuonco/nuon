import { expect, test } from 'bun:test'
import type { TInstallInputs } from '@/types'
import {
  cycleInputDiff,
  diffInputValues,
  displayInputValue,
} from './input-diff'

const inputs = (
  id: string,
  values: Record<string, string> = {},
  redacted: Record<string, string> = {}
): TInstallInputs => ({ id, values, redacted_values: redacted })

test('cycle diffs stay scoped to affected keys and hide both sides of a sensitive change', () => {
  const previous = inputs('old', { replicas: '2', other: 'a', token: 'old' })
  const revision = inputs(
    'pin',
    { replicas: '5', other: 'b' },
    { token: '********' }
  )
  expect(cycleInputDiff(['replicas', 'token'], previous, revision)).toEqual({
    before: 'replicas = "2"',
    after: 'replicas = "5"',
    namesOnly: ['token'],
  })
  expect(cycleInputDiff(['replicas'], undefined, revision)).toEqual({
    before: '',
    after: '',
    namesOnly: ['replicas'],
  })
})

test('diffInputValues finds changed, added, and removed keys', () => {
  const pinned = inputs('p', {
    region: 'us-east-1',
    replicas: '2',
    extra: 'gone',
  })
  const current = inputs('c', {
    region: 'us-east-2',
    replicas: '2',
    fresh: 'new',
  })
  expect(diffInputValues(pinned, current)).toEqual([
    { key: 'extra', pinned: 'gone', current: undefined },
    { key: 'fresh', pinned: undefined, current: 'new' },
    { key: 'region', pinned: 'us-east-1', current: 'us-east-2' },
  ])
})

test('diffInputValues treats keys masked on both sides as unchanged', () => {
  const pinned = inputs('p', {}, { db_password: '********' })
  const current = inputs('c', {}, { db_password: '********' })
  expect(diffInputValues(pinned, current)).toEqual([])
})

test('diffInputValues reports a sensitive key hidden on one side', () => {
  const pinned = inputs('p', { db_password: 'real-old' })
  const current = inputs('c', {}, { db_password: '********' })
  expect(diffInputValues(pinned, current)).toEqual([
    { key: 'db_password', pinned: 'real-old', current: '********' },
  ])
})

test('diffInputValues handles missing records', () => {
  expect(diffInputValues(undefined, undefined)).toEqual([])
  expect(diffInputValues(inputs('p', { a: '1' }), undefined)).toEqual([
    { key: 'a', pinned: '1', current: undefined },
  ])
})

test('displayInputValue prefers values and falls back to redacted', () => {
  expect(displayInputValue(inputs('p', { a: '1' }), 'a')).toBe('1')
  expect(displayInputValue(inputs('p', {}, { a: '********' }), 'a')).toBe(
    '********'
  )
  expect(displayInputValue(inputs('p'), 'a')).toBeUndefined()
  expect(displayInputValue(undefined, 'a')).toBeUndefined()
})

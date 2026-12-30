import { expect, test } from 'bun:test'
import { resolveLogSortDirection } from './log-sort'

test('uses preferred sort when the URL has no sort param', () => {
  expect(resolveLogSortDirection(new URLSearchParams(), 'asc')).toBe('asc')
  expect(resolveLogSortDirection(new URLSearchParams(), 'desc')).toBe('desc')
})

test('URL sort overrides the preferred default', () => {
  expect(
    resolveLogSortDirection(new URLSearchParams('sort=asc'), 'desc')
  ).toBe('asc')
  expect(
    resolveLogSortDirection(new URLSearchParams('sort=desc'), 'asc')
  ).toBe('desc')
})

test('defaults to newest first when neither URL nor preference is set', () => {
  expect(resolveLogSortDirection(new URLSearchParams())).toBe('desc')
})

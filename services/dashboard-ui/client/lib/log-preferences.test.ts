import { expect, test } from 'bun:test'
import {
  resolveLogSeverities,
  resolveLogSortDirection,
  resolveLogSystemLogs,
  resolveLogViewMode,
} from './log-preferences'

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

test('uses preferred view when the URL has no view param', () => {
  expect(resolveLogViewMode(new URLSearchParams(), 'raw')).toBe('raw')
  expect(resolveLogViewMode(new URLSearchParams(), 'structured')).toBe(
    'structured'
  )
})

test('URL view overrides the preferred default', () => {
  expect(resolveLogViewMode(new URLSearchParams('view=raw'), 'structured')).toBe(
    'raw'
  )
  expect(
    resolveLogViewMode(new URLSearchParams('view=structured'), 'raw')
  ).toBe('structured')
})

test('uses preferred system logs when the URL has no system_logs param', () => {
  expect(resolveLogSystemLogs(new URLSearchParams(), false)).toBe(false)
  expect(resolveLogSystemLogs(new URLSearchParams(), true)).toBe(true)
})

test('URL system_logs overrides the preferred default', () => {
  expect(
    resolveLogSystemLogs(new URLSearchParams('system_logs=false'), true)
  ).toBe(false)
  expect(
    resolveLogSystemLogs(new URLSearchParams('system_logs=true'), false)
  ).toBe(true)
})

test('uses preferred severities when the URL has none', () => {
  expect(
    resolveLogSeverities(new URLSearchParams(), ['Error', 'Fatal'])
  ).toStrictEqual(['Error', 'Fatal'])
})

test('URL severities override the preferred default', () => {
  expect(
    resolveLogSeverities(
      new URLSearchParams('severity=Trace&severity=Debug'),
      ['Info', 'Warn', 'Error', 'Fatal']
    )
  ).toStrictEqual(['Trace', 'Debug'])
})

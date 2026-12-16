import { describe, expect, test } from 'bun:test'
import type { TInstallWorkflow } from '@/types'
import {
  countPreviewRuns,
  isOutdatedPreviewRun,
  previewRunCountsLabel,
  previewRunState,
} from './preview-run-state'

const workflow = (
  status: string,
  extra: Partial<TInstallWorkflow> = {},
  sha = 'a1b2c3d4'
): TInstallWorkflow => ({
  id: `wf-${status}-${sha}`,
  status: { status: status as TInstallWorkflow['status']['status'] },
  app_branch_runs: [{ id: 'brun', head_sha: sha }],
  ...extra,
})

describe('previewRunState', () => {
  test('a run that has not started is queued', () => {
    expect(previewRunState(workflow('pending'))).toBe('queued')
    expect(previewRunState(workflow('queued'))).toBe('queued')
  })

  test('a run with a started time is running even while pending', () => {
    expect(
      previewRunState(
        workflow('pending', { started_at: '2026-10-28T09:40:00Z' })
      )
    ).toBe('running')
  })

  test('maps active, failed, cancelled and finished runs', () => {
    expect(previewRunState(workflow('building'))).toBe('running')
    expect(previewRunState(workflow('error', { finished: true }))).toBe(
      'failed'
    )
    expect(previewRunState(workflow('cancelled', { finished: true }))).toBe(
      'cancelled'
    )
    expect(previewRunState(workflow('success', { finished: true }))).toBe(
      'succeeded'
    )
  })
})

describe('isOutdatedPreviewRun', () => {
  test('flags a run for an older commit than the head', () => {
    expect(isOutdatedPreviewRun(workflow('building'), 'ffff0000')).toBe(true)
  })

  test('matches short and full shas', () => {
    expect(
      isOutdatedPreviewRun(workflow('building'), 'a1b2c3d4e5f67890')
    ).toBe(false)
  })

  test('is not outdated when either sha is unknown', () => {
    expect(isOutdatedPreviewRun(workflow('building'), undefined)).toBe(false)
    expect(isOutdatedPreviewRun(workflow('building', {}, ''), 'ffff')).toBe(
      false
    )
  })
})

describe('countPreviewRuns', () => {
  test('counts running, queued and outdated active runs only', () => {
    const counts = countPreviewRuns(
      [
        workflow('pending', {}, 'ffff0000'),
        workflow('building', {}, 'a1b2c3d4'),
        workflow('success', { finished: true }, 'a1b2c3d4'),
        workflow('error', { finished: true }, 'a1b2c3d4'),
      ],
      'ffff0000'
    )
    expect(counts).toEqual({ running: 1, queued: 1, outdated: 1 })
  })

  test('labels only the non-zero counts', () => {
    expect(previewRunCountsLabel({ running: 1, queued: 2, outdated: 0 })).toBe(
      '1 running · 2 queued'
    )
    expect(previewRunCountsLabel({ running: 0, queued: 1, outdated: 0 })).toBe(
      '1 queued'
    )
    expect(previewRunCountsLabel({ running: 0, queued: 0, outdated: 0 })).toBe(
      ''
    )
  })
})

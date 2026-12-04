import { describe, expect, test } from 'bun:test'
import type { TInstallWorkflowStep } from '@/types'
import { buildStepMetadata } from './use-run-template-builds'

const step = (name: string, metadata: Record<string, unknown>) =>
  ({
    id: name,
    name,
    status: { status: 'success', metadata },
  }) as TInstallWorkflowStep

const builds = [
  { component_id: 'sandbox', component_type: 'sandbox', status: 'success' },
  { component_id: 'stack', component_type: 'stack', status: 'skipped' },
]

describe('buildStepMetadata', () => {
  test.each(['building components and sandbox', 'package app version'])(
    'reads build rows from the "%s" step',
    (name) => {
      const meta = buildStepMetadata([
        step('fetch app config', { builds: [] }),
        step(name, { builds, sandbox_build_id: 'sbx_acme' }),
      ])
      expect(meta.builds).toEqual(builds)
      expect(meta.sandbox_build_id).toBe('sbx_acme')
    }
  )

  test('returns no rows when the run has no build step yet', () => {
    expect(buildStepMetadata([step('fetch commit', {})]).builds).toBeUndefined()
  })
})

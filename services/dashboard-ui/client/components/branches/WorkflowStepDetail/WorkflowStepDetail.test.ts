import { describe, expect, test } from 'bun:test'
import { isBuildStepName } from './WorkflowStepDetail'

describe('isBuildStepName', () => {
  test.each([
    'building components and sandbox',
    'building components and sandbox (skipped)',
    'package app version',
    'package app version (skipped)',
  ])('treats "%s" as the build step', (name) => {
    expect(isBuildStepName(name)).toBe(true)
  })

  test.each([
    'fetch commit',
    'compute differences',
    'deploy install group: default',
  ])('does not treat "%s" as the build step', (name) => {
    expect(isBuildStepName(name)).toBe(false)
  })
})

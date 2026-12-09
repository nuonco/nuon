import { describe, expect, test } from 'bun:test'
import type { TBuild } from '@/types'
import {
  buildMatchesInstallBranch,
  buildMatchesInstallConfig,
  defaultSelectedBuild,
  isDeployableBuild,
} from './BuildSelect'

describe('isDeployableBuild', () => {
  test('hides preview builds when the install has no app branch', () => {
    expect(isDeployableBuild({ is_preview: true } as TBuild)).toBe(false)
    expect(isDeployableBuild({ is_preview: false } as TBuild)).toBe(true)
    expect(isDeployableBuild({} as TBuild)).toBe(true)
  })

  test('keeps preview builds from the install app branch', () => {
    expect(
      isDeployableBuild(
        { is_preview: true, app_branch_id: 'br-1' } as TBuild,
        'br-1'
      )
    ).toBe(true)
    expect(
      isDeployableBuild(
        {
          is_preview: true,
          app_branch_run: { app_branch: { id: 'br-1' } },
        } as TBuild,
        'br-1'
      )
    ).toBe(true)
  })

  test('rejects preview builds from another branch or with no branch', () => {
    expect(
      isDeployableBuild(
        { is_preview: true, app_branch_id: 'br-other' } as TBuild,
        'br-1'
      )
    ).toBe(false)
    expect(isDeployableBuild({ is_preview: true } as TBuild, 'br-1')).toBe(
      false
    )
  })
})

describe('defaultSelectedBuild', () => {
  test('skips newer active preview builds and picks the newest non-preview active build', () => {
    const builds = [
      {
        id: 'bld-preview',
        is_preview: true,
        status_v2: { status: 'active' },
      },
      {
        id: 'bld-regular',
        is_preview: false,
        status_v2: { status: 'active' },
      },
    ] as TBuild[]

    expect(defaultSelectedBuild(builds)?.id).toBe('bld-regular')
  })

  test('returns undefined when only preview builds are active', () => {
    const builds = [
      {
        id: 'bld-preview',
        is_preview: true,
        status_v2: { status: 'active' },
      },
    ] as TBuild[]

    expect(defaultSelectedBuild(builds)).toBeUndefined()
  })
})

describe('buildMatchesInstallConfig', () => {
  test('matches when the build and install share an app config', () => {
    const build = {
      component_config_connection: { app_config_id: 'cfg-1' },
    } as TBuild

    expect(buildMatchesInstallConfig(build, 'cfg-1')).toBe(true)
  })

  test('does not match when the build was created from another app config', () => {
    const build = {
      component_config_connection: { app_config_id: 'cfg-other' },
    } as TBuild

    expect(buildMatchesInstallConfig(build, 'cfg-1')).toBe(false)
  })

  test('stays quiet when either config id is missing', () => {
    expect(buildMatchesInstallConfig({} as TBuild, 'cfg-1')).toBe(true)
    expect(
      buildMatchesInstallConfig(
        { component_config_connection: { app_config_id: 'cfg-1' } } as TBuild,
        undefined
      )
    ).toBe(true)
  })
})

describe('buildMatchesInstallBranch', () => {
  test('keeps every build when the install has no app branch', () => {
    expect(buildMatchesInstallBranch({} as TBuild, undefined)).toBe(true)
  })

  test('matches the build app branch id', () => {
    expect(
      buildMatchesInstallBranch({ app_branch_id: 'br-1' } as TBuild, 'br-1')
    ).toBe(true)
  })

  test('matches the nested app branch when the build column is empty', () => {
    expect(
      buildMatchesInstallBranch(
        { app_branch_run: { app_branch: { id: 'br-1' } } } as TBuild,
        'br-1'
      )
    ).toBe(true)
  })

  test('rejects a build from another app branch', () => {
    expect(
      buildMatchesInstallBranch({ app_branch_id: 'br-other' } as TBuild, 'br-1')
    ).toBe(false)
  })

  test('rejects a build with no branch when the install is on one', () => {
    expect(buildMatchesInstallBranch({} as TBuild, 'br-1')).toBe(false)
  })
})

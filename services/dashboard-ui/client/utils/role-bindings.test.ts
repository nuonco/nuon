import { describe, expect, test } from 'bun:test'
import { nativeRoleBindings } from '@/lib/fixtures/role-bindings'
import {
  isReadOnlyBinding,
  orgPresetChangeDisabled,
  orgPresetRole,
  roleAssignments,
} from './role-bindings'

describe('native role assignments', () => {
  test('native assignments replace rather than merge legacy roles', () => {
    const assignments = roleAssignments({
      roles: [{ title: 'Stale admin', role_type: 'org_admin' }],
      role_bindings: nativeRoleBindings,
    })
    expect(assignments.map(({ title }) => title)).toEqual([
      'Org Admin',
      'App Reader',
      'Install Reader',
      'Runner',
    ])
    expect(assignments[1].scopeId).toBe('app-acme-payments')
    expect(assignments[2].scope).toBe('All installs · current and future')
    expect(assignments[2].scopeId).toBeUndefined()
  })

  test('an empty native list never resurrects legacy access', () => {
    expect(
      roleAssignments({ role_bindings: [], roles: [{ title: 'Stale admin' }] })
    ).toEqual([])
    expect(
      orgPresetRole({ role_bindings: [], roles: [{ role_type: 'org_admin' }] })
    ).toBe('')
  })

  test('legacy compatibility shows every role only when bindings are absent', () => {
    expect(
      roleAssignments({ roles: [{ title: 'Admin' }, { title: 'Reader' }] })
    ).toHaveLength(2)
    expect(
      roleAssignments({ role_bindings: null, roles: [{ title: 'Admin' }] })[0]
        .scope
    ).toContain('Scope unavailable')
  })

  test('the same role at two scopes remains two assignments', () => {
    expect(
      roleAssignments({
        role_bindings: [
          nativeRoleBindings[1],
          {
            ...nativeRoleBindings[1],
            id: 'second',
            scope_id: 'app-acme-other',
          },
        ],
      })
    ).toHaveLength(2)
  })

  test('managed definitions are assignable; system and workload bindings are not', () => {
    expect(isReadOnlyBinding(nativeRoleBindings[0])).toBe(false)
    expect(
      isReadOnlyBinding({ source: 'system', role: { workload_only: false } })
    ).toBe(true)
    expect(
      isReadOnlyBinding({ source: 'backfill', role: { workload_only: true } })
    ).toBe(true)
    expect(orgPresetChangeDisabled({ role_bindings: nativeRoleBindings })).toBe(
      false
    )
    expect(
      orgPresetChangeDisabled({ role_bindings: [nativeRoleBindings[3]] })
    ).toBe(true)
  })

  test('org preset selection ignores first scoped role and maps the reader compatibility value', () => {
    expect(
      orgPresetRole({ role_bindings: [...nativeRoleBindings].reverse() })
    ).toBe('org_admin')
    expect(
      orgPresetRole({
        role_bindings: [
          { ...nativeRoleBindings[0], role: { system_key: 'org_reader' } },
        ],
      })
    ).toBe('org_read_only')
    expect(orgPresetRole({ role_bindings: [nativeRoleBindings[1]] })).toBe('')
  })

  test('partial responses have explicit fallback labels', () => {
    expect(roleAssignments({ role_bindings: [{}] })[0]).toMatchObject({
      title: 'Unknown role',
      scope: 'Scope unavailable',
    })
  })

  test.each([false, true])(
    'Admin takes precedence over Reader, reversed=%s',
    (reverse) => {
      const bindings = [
        {
          ...nativeRoleBindings[0],
          role: { system_key: 'org_reader' as const },
        },
        nativeRoleBindings[0],
      ]
      expect(
        orgPresetRole({
          role_bindings: reverse ? bindings.reverse() : bindings,
        })
      ).toBe('org_admin')
    }
  )

  test('an org wildcard still identifies the owning org, not every org', () => {
    expect(
      roleAssignments({
        role_bindings: [{ ...nativeRoleBindings[0], scope_id: '*' }],
      })[0]
    ).toMatchObject({ scope: 'Org-wide', scopeId: 'org-acme' })
  })

  test('wildcards use the current-and-future label only for app and install scopes', () => {
    const assignments = roleAssignments({
      role_bindings: [
        { ...nativeRoleBindings[1], id: 'app-all', scope_id: '*' },
        { ...nativeRoleBindings[2], id: 'install-all', scope_id: '*' },
        {
          ...nativeRoleBindings[3],
          id: 'job-all',
          scope_kind: 'runner-job',
          scope_id: '*',
        },
        {
          ...nativeRoleBindings[3],
          id: 'phone-home-all',
          scope_kind: 'phone_home',
          scope_id: '*',
        },
      ],
    })
    expect(assignments.map(({ scope }) => scope)).toEqual([
      'All apps · current and future',
      'All installs · current and future',
      'Runner job · All of this kind',
      'Phone home · All of this kind',
    ])
  })
})

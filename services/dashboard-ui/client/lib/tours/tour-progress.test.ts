import { expect, test } from 'bun:test'
import type { TAccount, TOrg } from '@/types/ctl-api.types'
import {
  mergeTourProgress,
  parseTourProgress,
  readTourProgress,
  tourRoleForOrg,
  tourUserFromAccount,
} from './tour-progress'

const binding = (orgId: string, systemKey: string) =>
  ({
    org_id: orgId,
    scope_kind: 'org',
    role: { system_key: systemKey },
  }) as NonNullable<TAccount['role_bindings']>[number]

test('role comes from org-scoped bindings for this org only', () => {
  const account = {
    role_bindings: [
      binding('org-1', 'org_reader'),
      binding('org-2', 'org_admin'),
    ],
  } as TAccount
  expect(tourRoleForOrg(account, 'org-1')).toBe('org_read_only')
  expect(tourRoleForOrg(account, 'org-2')).toBe('org_admin')
})

test('legacy roles are used when bindings are missing', () => {
  const account = {
    roles: [
      { org_id: 'org-1', role_type: 'org_builder' },
      { org_id: 'org-2', role_type: 'org_admin' },
    ],
  } as TAccount
  expect(tourRoleForOrg(account, 'org-1')).toBe('org_builder')
})

test('unknown roles fall back to the least privileged role', () => {
  expect(tourRoleForOrg(undefined, 'org-1')).toBe('org_read_only')
})

test('tour user lists unfinished journeys and enabled flags', () => {
  const account = {
    created_at: '2026-12-02T10:00:00Z',
    role_bindings: [binding('org-1', 'org_admin')],
    user_journeys: [
      { name: 'first_run', steps: [{ name: 'start', complete: false }] },
      { name: 'evaluation', steps: [{ name: 'done', complete: true }] },
      { name: 'product_tours', steps: [{ name: 'progress', complete: false }] },
    ],
  } as TAccount
  const org = {
    id: 'org-1',
    features: { 'product-tours': true, 'fleet-view': false },
  } as TOrg
  expect(tourUserFromAccount(account, org)).toStrictEqual({
    role: 'org_admin',
    accountCreatedAt: '2026-12-02T10:00:00Z',
    pendingJourneys: ['first_run'],
    flags: ['product-tours'],
  })
})

test('progress is read from the product_tours journey and ignores bad entries', () => {
  const account = {
    user_journeys: [
      {
        name: 'product_tours',
        steps: [
          {
            name: 'progress',
            metadata: {
              'dashboard-intro': { version: 1, status: 'completed' },
              'app-branches': null,
              broken: { version: '1', status: 'completed' },
            },
          },
        ],
      },
    ],
  } as unknown as TAccount
  expect(readTourProgress(account)).toStrictEqual({
    'dashboard-intro': { version: 1, status: 'completed' },
  })
  expect(parseTourProgress(undefined)).toStrictEqual({})
})

test('merging keeps the newest version of each tour', () => {
  expect(
    mergeTourProgress(
      { a: { version: 2, status: 'completed' } },
      {
        a: { version: 1, status: 'dismissed' },
        b: { version: 1, status: 'dismissed' },
      }
    )
  ).toStrictEqual({
    a: { version: 2, status: 'completed' },
    b: { version: 1, status: 'dismissed' },
  })
})

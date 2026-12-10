import { beforeEach, expect, mock, test } from 'bun:test'
import type { TTour } from './tour-schema'

let orgBranches: { id: string; app_id: string }[] = []
let appBranches: Record<string, { id: string; app_id: string }[]> = {}
let apps: { id: string }[] = []

const realBranches = await import('@/lib/ctl-api/branches')
const realApps = await import('@/lib/ctl-api/apps')

mock.module('@/lib/ctl-api/branches', () => ({
  ...realBranches,
  getBranches: async () => ({ data: orgBranches }),
}))

mock.module('@/lib/ctl-api/apps', () => ({
  ...realApps,
  getApps: async () => ({ data: apps }),
  getAppBranches: async ({ appId }: { appId: string }) => ({
    data: appBranches[appId] ?? [],
  }),
}))

const { resolveTourPath } = await import('./tour-path')

const tour = (route: string) => ({ trigger: { route } }) as TTour

const BRANCH_ROUTE = '/:orgId/apps/:appId/branches/:branchId'

beforeEach(() => {
  orgBranches = [{ id: 'branch-1', app_id: 'app-1' }]
  appBranches = { 'app-2': [{ id: 'branch-2', app_id: 'app-2' }] }
  apps = [{ id: 'app-1' }]
})

test('fills only the org for org-level tours', async () => {
  expect(
    await resolveTourPath(tour('/:orgId'), {
      orgId: 'org-1',
      pathname: '/org-1/settings',
    })
  ).toBe('/org-1')
})

test('sends branch tours to the first org branch', async () => {
  expect(
    await resolveTourPath(tour(BRANCH_ROUTE), {
      orgId: 'org-1',
      pathname: '/org-1',
    })
  ).toBe('/org-1/apps/app-1/branches/branch-1')
})

test('prefers a branch of the app the user is on', async () => {
  expect(
    await resolveTourPath(tour(BRANCH_ROUTE), {
      orgId: 'org-1',
      pathname: '/org-1/apps/app-2/components',
    })
  ).toBe('/org-1/apps/app-2/branches/branch-2')
})

test('falls back to any branch when the current app has none', async () => {
  expect(
    await resolveTourPath(tour(BRANCH_ROUTE), {
      orgId: 'org-1',
      pathname: '/org-1/apps/app-3',
    })
  ).toBe('/org-1/apps/app-1/branches/branch-1')
})

test('reuses the branch from a branch sub-page', async () => {
  expect(
    await resolveTourPath(tour(BRANCH_ROUTE), {
      orgId: 'org-1',
      pathname: '/org-1/apps/app-2/branches/branch-9/runs',
    })
  ).toBe('/org-1/apps/app-2/branches/branch-9')
})

test('returns null when the org has no branches', async () => {
  orgBranches = []
  appBranches = {}
  expect(
    await resolveTourPath(tour(BRANCH_ROUTE), {
      orgId: 'org-1',
      pathname: '/org-1',
    })
  ).toBeNull()
})

test('fills the app for app-level tours', async () => {
  expect(
    await resolveTourPath(tour('/:orgId/apps/:appId'), {
      orgId: 'org-1',
      pathname: '/org-1',
    })
  ).toBe('/org-1/apps/app-1')
})

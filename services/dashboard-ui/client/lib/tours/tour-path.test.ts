import { beforeEach, expect, test } from 'bun:test'
import { resolveTourPath } from './tour-path'
import type { TTour } from './tour-schema'

let orgBranches: { id: string; app_id: string }[] = []
let appBranches: Record<string, { id: string; app_id: string }[]> = {}
let orgInstalls: { id: string; app_id: string }[] = []
let appInstalls: Record<string, { id: string; app_id: string }[]> = {}
let apps: { id: string }[] = []

const deps = {
  getApps: async () => ({ data: apps }),
  getBranches: async () => ({ data: orgBranches }),
  getAppBranches: async ({ appId }: { appId: string }) => ({
    data: appBranches[appId] ?? [],
  }),
  getInstalls: async () => ({ data: orgInstalls }),
  getAppInstalls: async ({ appId }: { appId: string }) => ({
    data: appInstalls[appId] ?? [],
  }),
}

const tour = (route: string) => ({ trigger: { route } }) as TTour

const BRANCH_ROUTE = '/:orgId/apps/:appId/branches/:branchId'
const INSTALL_ROUTE = '/:orgId/apps/:appId/installs/:installId/reconcile'

beforeEach(() => {
  orgBranches = [{ id: 'branch-1', app_id: 'app-1' }]
  appBranches = { 'app-2': [{ id: 'branch-2', app_id: 'app-2' }] }
  orgInstalls = [{ id: 'install-1', app_id: 'app-1' }]
  appInstalls = { 'app-2': [{ id: 'install-2', app_id: 'app-2' }] }
  apps = [{ id: 'app-1' }]
})

test('fills only the org for org-level tours', async () => {
  expect(
    await resolveTourPath(
      tour('/:orgId'),
      { orgId: 'org-1', pathname: '/org-1/settings' },
      deps
    )
  ).toBe('/org-1')
})

test('sends branch tours to the first org branch', async () => {
  expect(
    await resolveTourPath(
      tour(BRANCH_ROUTE),
      { orgId: 'org-1', pathname: '/org-1' },
      deps
    )
  ).toBe('/org-1/apps/app-1/branches/branch-1')
})

test('prefers a branch of the app the user is on', async () => {
  expect(
    await resolveTourPath(
      tour(BRANCH_ROUTE),
      { orgId: 'org-1', pathname: '/org-1/apps/app-2/components' },
      deps
    )
  ).toBe('/org-1/apps/app-2/branches/branch-2')
})

test('falls back to any branch when the current app has none', async () => {
  expect(
    await resolveTourPath(
      tour(BRANCH_ROUTE),
      { orgId: 'org-1', pathname: '/org-1/apps/app-3' },
      deps
    )
  ).toBe('/org-1/apps/app-1/branches/branch-1')
})

test('reuses the branch from a branch sub-page', async () => {
  expect(
    await resolveTourPath(
      tour(BRANCH_ROUTE),
      { orgId: 'org-1', pathname: '/org-1/apps/app-2/branches/branch-9/runs' },
      deps
    )
  ).toBe('/org-1/apps/app-2/branches/branch-9')
})

test('returns null when the org has no branches', async () => {
  orgBranches = []
  appBranches = {}
  expect(
    await resolveTourPath(
      tour(BRANCH_ROUTE),
      { orgId: 'org-1', pathname: '/org-1' },
      deps
    )
  ).toBeNull()
})

test('fills the app for app-level tours', async () => {
  expect(
    await resolveTourPath(
      tour('/:orgId/apps/:appId'),
      { orgId: 'org-1', pathname: '/org-1' },
      deps
    )
  ).toBe('/org-1/apps/app-1')
})

test('sends install tours to the first org install', async () => {
  expect(
    await resolveTourPath(
      tour(INSTALL_ROUTE),
      { orgId: 'org-1', pathname: '/org-1' },
      deps
    )
  ).toBe('/org-1/apps/app-1/installs/install-1/reconcile')
})

test('prefers an install of the app the user is on', async () => {
  expect(
    await resolveTourPath(
      tour(INSTALL_ROUTE),
      { orgId: 'org-1', pathname: '/org-1/apps/app-2/components' },
      deps
    )
  ).toBe('/org-1/apps/app-2/installs/install-2/reconcile')
})

test('falls back to any install when the current app has none', async () => {
  expect(
    await resolveTourPath(
      tour(INSTALL_ROUTE),
      { orgId: 'org-1', pathname: '/org-1/apps/app-3' },
      deps
    )
  ).toBe('/org-1/apps/app-1/installs/install-1/reconcile')
})

test('reuses the install from an install sub-page', async () => {
  expect(
    await resolveTourPath(
      tour(INSTALL_ROUTE),
      {
        orgId: 'org-1',
        pathname: '/org-1/apps/app-2/installs/install-9/components',
      },
      deps
    )
  ).toBe('/org-1/apps/app-2/installs/install-9/reconcile')
})

test('returns null when the org has no installs', async () => {
  orgInstalls = []
  appInstalls = {}
  expect(
    await resolveTourPath(
      tour(INSTALL_ROUTE),
      { orgId: 'org-1', pathname: '/org-1' },
      deps
    )
  ).toBeNull()
})

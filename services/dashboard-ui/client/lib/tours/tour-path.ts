import { generatePath, matchPath } from 'react-router'
import { getAppBranches, getAppInstalls, getApps } from '@/lib/ctl-api/apps'
import { getBranches } from '@/lib/ctl-api/branches'
import { getInstalls } from '@/lib/ctl-api/installs'
import type { TTour } from './tour-schema'

type TTourParams = Record<string, string | undefined>

export const tourRouteParams = (tour: TTour) =>
  Array.from(tour.trigger.route.matchAll(/:([A-Za-z]+)/g), (m) => m[1])

const paramsFromPathname = (pathname: string): TTourParams => ({
  ...matchPath({ path: '/:orgId/apps/:appId/*' }, pathname)?.params,
  ...matchPath({ path: '/:orgId/apps/:appId/branches/:branchId/*' }, pathname)
    ?.params,
  ...matchPath({ path: '/:orgId/apps/:appId/installs/:installId/*' }, pathname)
    ?.params,
})

type TTourPathDeps = {
  getAppBranches: (args: {
    orgId: string
    appId: string
    limit: number
  }) => Promise<{ data?: { id?: string; app_id?: string }[] }>
  getAppInstalls: (args: {
    orgId: string
    appId: string
    limit: number
  }) => Promise<{ data?: { id?: string; app_id?: string }[] }>
  getApps: (args: {
    orgId: string
    limit: number
  }) => Promise<{ data?: { id?: string }[] }>
  getBranches: (args: {
    orgId: string
    limit: number
  }) => Promise<{ data?: { id?: string; app_id?: string }[] }>
  getInstalls: (args: {
    orgId: string
    limit: number
  }) => Promise<{ data?: { id?: string; app_id?: string }[] }>
}

const defaultDeps: TTourPathDeps = {
  getAppBranches,
  getAppInstalls,
  getApps,
  getBranches,
  getInstalls,
}

const firstBranch = async (
  deps: TTourPathDeps,
  orgId: string,
  appId?: string
) => {
  const { data } = appId
    ? await deps.getAppBranches({ orgId, appId, limit: 1 })
    : await deps.getBranches({ orgId, limit: 1 })
  return data?.[0]
}

const firstInstall = async (
  deps: TTourPathDeps,
  orgId: string,
  appId?: string
) => {
  const { data } = appId
    ? await deps.getAppInstalls({ orgId, appId, limit: 1 })
    : await deps.getInstalls({ orgId, limit: 1 })
  return data?.[0]
}

const firstApp = async (deps: TTourPathDeps, orgId: string) => {
  const { data } = await deps.getApps({ orgId, limit: 1 })
  return data?.[0]
}

export const resolveTourPath = async (
  tour: TTour,
  { orgId, pathname }: { orgId: string; pathname: string },
  deps: TTourPathDeps = defaultDeps
) => {
  const needed = tourRouteParams(tour)
  const params: TTourParams = { ...paramsFromPathname(pathname), orgId }

  if (needed.includes('branchId') && !params.branchId) {
    const branch =
      (await firstBranch(deps, orgId, params.appId)) ??
      (params.appId ? await firstBranch(deps, orgId) : undefined)
    params.branchId = branch?.id
    params.appId = branch?.app_id
  }

  if (needed.includes('installId') && !params.installId) {
    const install =
      (await firstInstall(deps, orgId, params.appId)) ??
      (params.appId ? await firstInstall(deps, orgId) : undefined)
    params.installId = install?.id
    params.appId = install?.app_id
  }

  if (needed.includes('appId') && !params.appId) {
    params.appId = (await firstApp(deps, orgId))?.id
  }

  if (needed.some((param) => !params[param])) return null
  return generatePath(tour.trigger.route, params)
}

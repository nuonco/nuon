import { generatePath, matchPath } from 'react-router'
import { getAppBranches, getApps } from '@/lib/ctl-api/apps'
import { getBranches } from '@/lib/ctl-api/branches'
import type { TTour } from './tour-schema'

type TTourParams = Record<string, string | undefined>

export const tourRouteParams = (tour: TTour) =>
  Array.from(tour.trigger.route.matchAll(/:([A-Za-z]+)/g), (m) => m[1])

const paramsFromPathname = (pathname: string): TTourParams => ({
  ...matchPath({ path: '/:orgId/apps/:appId/*' }, pathname)?.params,
  ...matchPath({ path: '/:orgId/apps/:appId/branches/:branchId/*' }, pathname)
    ?.params,
})

const firstBranch = async (orgId: string, appId?: string) => {
  const { data } = appId
    ? await getAppBranches({ orgId, appId, limit: 1 })
    : await getBranches({ orgId, limit: 1 })
  return data?.[0]
}

const firstApp = async (orgId: string) => {
  const { data } = await getApps({ orgId, limit: 1 })
  return data?.[0]
}

export const resolveTourPath = async (
  tour: TTour,
  { orgId, pathname }: { orgId: string; pathname: string }
) => {
  const needed = tourRouteParams(tour)
  const params: TTourParams = { ...paramsFromPathname(pathname), orgId }

  if (needed.includes('branchId') && !params.branchId) {
    const branch =
      (await firstBranch(orgId, params.appId)) ??
      (params.appId ? await firstBranch(orgId) : undefined)
    params.branchId = branch?.id
    params.appId = branch?.app_id
  }

  if (needed.includes('appId') && !params.appId) {
    params.appId = (await firstApp(orgId))?.id
  }

  if (needed.some((param) => !params[param])) return null
  return generatePath(tour.trigger.route, params)
}

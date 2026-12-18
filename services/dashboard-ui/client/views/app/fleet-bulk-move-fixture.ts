import { appFleet } from '@/components/fleet/AppFleet/AppFleet.fixtures'
import { FLEET_NONE } from '@/lib'
import type {
  TAppBranchInstallGroup,
  TAppFleet,
  TAppFleetBranch,
  TAppFleetCounts,
  TAppFleetGroup,
  TAppFleetInstall,
} from '@/types'
import type { TFixture, TFixtureReply } from '@/views/install/install-fixture'
import { VIEW_APP_ID } from '@/views/install/install-fixture'
import { appFixture } from './app-fixtures'

const ok = (body: unknown, paginated = false): TFixtureReply => ({
  body,
  paginated,
})

const countsOf = (installs: TAppFleetInstall[]): TAppFleetCounts => {
  const counts: TAppFleetCounts = {
    total: installs.length,
    matched: installs.length,
    applied: 0,
    behind: 0,
    unknown: 0,
  }
  for (const item of installs) {
    const key = (item.rollout ?? 'unknown') as 'applied' | 'behind' | 'unknown'
    counts[key] = (counts[key] ?? 0) + 1
  }
  return counts
}

const sumCounts = (groups: TAppFleetGroup[]): TAppFleetCounts =>
  groups.reduce<TAppFleetCounts>(
    (acc, group) => ({
      total: (acc.total ?? 0) + (group.counts?.total ?? 0),
      matched: (acc.matched ?? 0) + (group.counts?.matched ?? 0),
      applied: (acc.applied ?? 0) + (group.counts?.applied ?? 0),
      behind: (acc.behind ?? 0) + (group.counts?.behind ?? 0),
      unknown: (acc.unknown ?? 0) + (group.counts?.unknown ?? 0),
    }),
    {}
  )

const refreshBranch = (branch: TAppFleetBranch): TAppFleetBranch => {
  const groups = (branch.groups ?? []).map((group) => {
    const installs = group.installs ?? []
    return {
      ...group,
      installs,
      counts: countsOf(installs),
      has_more: false,
    }
  })
  return {
    ...branch,
    groups,
    counts: sumCounts(groups),
  }
}

const refreshFleet = (fleet: TAppFleet): TAppFleet => {
  const branches = (fleet.branches ?? []).map(refreshBranch)
  const summary = sumCounts(branches.flatMap((branch) => branch.groups ?? []))
  return {
    ...fleet,
    branches,
    summary: {
      ...summary,
      runner_not_active: fleet.summary?.runner_not_active ?? 0,
    },
  }
}

const fleetInstallsOf = (fleet: TAppFleet, url: URL) => {
  const branchId = url.searchParams.get('app_branch_id')
  const groupName = url.searchParams.get('app_branch_group')
  return (fleet.branches ?? []).flatMap((branch) => {
    if (branchId && branchId !== FLEET_NONE && branch.id !== branchId) {
      return []
    }
    if (branchId === FLEET_NONE && branch.id) return []
    return (branch.groups ?? []).flatMap((group) => {
      if (groupName && groupName !== FLEET_NONE && group.name !== groupName) {
        return []
      }
      if (groupName === FLEET_NONE && group.name) return []
      return group.installs ?? []
    })
  })
}

const groupsFromFleetBranch = (
  branch?: TAppFleetBranch
): TAppBranchInstallGroup[] =>
  (branch?.groups ?? [])
    .filter((group) => group.name)
    .map((group, index) => ({
      id: `grp-${branch?.id}-${group.name}`,
      name: group.name,
      order: group.order ?? index,
      default: group.name === 'production',
      label_selector: group.match_labels
        ? { match_labels: group.match_labels }
        : undefined,
    }))

const branchPayload = (
  branchId: string,
  branchName: string,
  groups: TAppBranchInstallGroup[],
  configNumber: number
) => ({
  id: branchId,
  name: branchName,
  app_id: VIEW_APP_ID,
  configs: [
    {
      id: `bcfg-${branchId}-${configNumber}`,
      config_number: configNumber,
      version: configNumber,
      connected_github_vcs_config: {
        repo: 'acme/payments',
        branch: branchName,
      },
      install_groups: groups,
    },
  ],
})

const parseBody = (init?: RequestInit) => {
  if (!init?.body) return {}
  if (typeof init.body === 'string') {
    try {
      return JSON.parse(init.body) as Record<string, unknown>
    } catch {
      return {}
    }
  }
  return {}
}

const ensureGroup = (
  branch: TAppFleetBranch,
  groupName: string
): TAppFleetGroup => {
  const existing = (branch.groups ?? []).find((group) => group.name === groupName)
  if (existing) return existing
  const created: TAppFleetGroup = {
    name: groupName,
    order: branch.groups?.length ?? 0,
    match_labels: {},
    installs: [],
    counts: countsOf([]),
    has_more: false,
  }
  branch.groups = [...(branch.groups ?? []), created]
  return created
}

const takeInstall = (
  branch: TAppFleetBranch,
  installId: string
): TAppFleetInstall | undefined => {
  for (const group of branch.groups ?? []) {
    const installs = group.installs ?? []
    const index = installs.findIndex((install) => install.id === installId)
    if (index === -1) continue
    const [install] = installs.splice(index, 1)
    group.installs = installs
    return install
  }
  return undefined
}

export const interactiveFleetBulkMoveFixture = (): TFixture => {
  let fleet = refreshFleet(structuredClone(appFleet))
  const configNumbers = new Map<string, number>()
  const branchGroups = new Map<string, TAppBranchInstallGroup[]>()

  for (const branch of fleet.branches ?? []) {
    if (!branch.id) continue
    configNumbers.set(branch.id, 1)
    branchGroups.set(branch.id, groupsFromFleetBranch(branch))
  }

  const base = appFixture('fleet')

  return (url, init) => {
    const path = url.pathname
    const method = (init?.method ?? 'GET').toUpperCase()

    if (path === `/v1/apps/${VIEW_APP_ID}/fleet`) {
      return ok(fleet)
    }

    if (path === `/v1/apps/${VIEW_APP_ID}/fleet/installs`) {
      return ok(fleetInstallsOf(fleet, url), true)
    }

    const branchMatch = path.match(
      new RegExp(`^/v1/apps/${VIEW_APP_ID}/branches/([^/]+)$`)
    )
    if (branchMatch && method === 'GET') {
      const branchId = branchMatch[1]
      const branch = (fleet.branches ?? []).find((item) => item.id === branchId)
      if (!branch?.id) return { body: { error: 'Branch not found' }, status: 404 }
      return ok(
        branchPayload(
          branch.id,
          branch.name ?? branch.id,
          branchGroups.get(branch.id) ?? groupsFromFleetBranch(branch),
          configNumbers.get(branch.id) ?? 1
        )
      )
    }

    const configMatch = path.match(
      new RegExp(`^/v1/apps/${VIEW_APP_ID}/branches/([^/]+)/configs$`)
    )
    if (configMatch && method === 'POST') {
      const branchId = configMatch[1]
      const branch = (fleet.branches ?? []).find((item) => item.id === branchId)
      if (!branch?.id) return { body: { error: 'Branch not found' }, status: 404 }

      const body = parseBody(init)
      const nextGroups = (Array.isArray(body.install_groups)
        ? body.install_groups
        : []) as TAppBranchInstallGroup[]
      const nextNumber = (configNumbers.get(branchId) ?? 1) + 1
      configNumbers.set(branchId, nextNumber)
      branchGroups.set(
        branchId,
        nextGroups.map((group, index) => ({
          ...group,
          id: group.id ?? `grp-${branchId}-${group.name}`,
          order: group.order ?? index,
        }))
      )

      for (const group of nextGroups) {
        if (group.name) ensureGroup(branch, group.name)
      }
      fleet = refreshFleet(fleet)

      return ok(
        branchPayload(
          branch.id,
          branch.name ?? branch.id,
          branchGroups.get(branchId) ?? [],
          nextNumber
        ).configs[0]
      )
    }

    const moveMatch = path.match(/^\/v1\/installs\/([^/]+)\/app-branch$/)
    if (moveMatch && method === 'PATCH') {
      const installId = moveMatch[1]
      const body = parseBody(init)
      const branchId = String(body.app_branch_id ?? '')
      const targetGroup = String(body.app_branch_group ?? '')
      const labelPatch =
        body.labels && typeof body.labels === 'object'
          ? (body.labels as Record<string, string>)
          : undefined

      const branch = (fleet.branches ?? []).find((item) => item.id === branchId)
      if (!branch?.id || !targetGroup) {
        return {
          body: { error: 'Unable to move install' },
          status: 400,
        }
      }

      const install = takeInstall(branch, installId)
      if (!install) {
        return { body: { error: 'Install not found' }, status: 404 }
      }

      const destination = ensureGroup(branch, targetGroup)
      const moved: TAppFleetInstall = {
        ...install,
        app_branch_id: branchId,
        app_branch_group: targetGroup,
        labels: {
          ...(install.labels ?? {}),
          ...(labelPatch ?? {}),
        },
      }
      destination.installs = [...(destination.installs ?? []), moved]
      fleet = refreshFleet(fleet)

      return ok({
        id: moved.id,
        name: moved.name,
        app_id: VIEW_APP_ID,
        app_branch_id: branchId,
        app_branch_group: targetGroup,
        labels: moved.labels,
      })
    }

    return base(url, init)
  }
}

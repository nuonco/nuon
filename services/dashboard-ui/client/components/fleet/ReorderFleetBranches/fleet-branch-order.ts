import { FLEET_NONE } from '@/lib'

export type TFleetBranchOrderItem = {
  id?: string | null
  name?: string | null
}

export const fleetBranchOrderId = (branch: TFleetBranchOrderItem) =>
  branch.id || FLEET_NONE

export const fleetBranchOrderLabel = (branch: TFleetBranchOrderItem) =>
  branch.name || branch.id || 'Not on a branch'

export const fleetBranchOrderStorageKey = (appId: string) =>
  `nuon.fleet.branchOrder.${appId}`

export const readFleetBranchOrder = (appId?: string): string[] => {
  if (!appId) return []
  try {
    const stored = localStorage.getItem(fleetBranchOrderStorageKey(appId))
    if (!stored) return []
    const parsed = JSON.parse(stored)
    return Array.isArray(parsed)
      ? parsed.filter((id): id is string => typeof id === 'string')
      : []
  } catch {
    return []
  }
}

export const writeFleetBranchOrder = (appId: string, order: string[]) => {
  try {
    localStorage.setItem(
      fleetBranchOrderStorageKey(appId),
      JSON.stringify(order)
    )
  } catch {}
}

export const mergeFleetBranchOrder = <T extends TFleetBranchOrderItem>(
  branches: T[],
  order: string[]
): T[] => {
  if (!order.length || branches.length < 2) return branches

  const byId = new Map(branches.map((branch) => [fleetBranchOrderId(branch), branch]))
  const ordered: T[] = []

  for (const id of order) {
    const branch = byId.get(id)
    if (!branch) continue
    ordered.push(branch)
    byId.delete(id)
  }

  for (const branch of branches) {
    const id = fleetBranchOrderId(branch)
    if (!byId.has(id)) continue
    ordered.push(branch)
    byId.delete(id)
  }

  return ordered
}

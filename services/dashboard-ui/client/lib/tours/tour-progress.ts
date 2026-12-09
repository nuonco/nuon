import type { TAccount, TOrg } from '@/types/ctl-api.types'
import type { TTourUser } from './tour-eligibility'
import { TOUR_ROLES, type TTour, type TTourRole } from './tour-schema'

export const PRODUCT_TOURS_JOURNEY = 'product_tours'
export const PRODUCT_TOURS_STEP = 'progress'

export type TTourCloseReason = 'completed' | 'dismissed'

export type TTourProgressEntry = { version: number; status: TTourCloseReason }

export type TTourProgress = Record<string, TTourProgressEntry>

export const hasSeenTour = (progress: TTourProgress, tour: TTour) =>
  (progress[tour.id]?.version ?? 0) >= tour.version

const isProgressEntry = (value: unknown): value is TTourProgressEntry => {
  const entry = value as TTourProgressEntry | null
  return (
    typeof entry?.version === 'number' &&
    (entry.status === 'completed' || entry.status === 'dismissed')
  )
}

export const parseTourProgress = (
  metadata: Record<string, unknown> | undefined | null
): TTourProgress =>
  Object.fromEntries(
    Object.entries(metadata ?? {}).filter(([, value]) => isProgressEntry(value))
  ) as TTourProgress

export const findToursJourney = (account?: TAccount | null) =>
  account?.user_journeys?.find(
    (journey) => journey?.name === PRODUCT_TOURS_JOURNEY
  )

export const readTourProgress = (account?: TAccount | null): TTourProgress =>
  parseTourProgress(
    findToursJourney(account)?.steps?.find(
      (step) => step?.name === PRODUCT_TOURS_STEP
    )?.metadata
  )

export const mergeTourProgress = (...sources: TTourProgress[]): TTourProgress =>
  sources.reduce<TTourProgress>((merged, source) => {
    for (const [id, entry] of Object.entries(source)) {
      if (!merged[id] || entry.version >= merged[id].version) merged[id] = entry
    }
    return merged
  }, {})

export const tourRoleForOrg = (
  account: Pick<TAccount, 'role_bindings' | 'roles'> | undefined | null,
  orgId: string | undefined
): TTourRole => {
  if (account?.role_bindings != null) {
    const isAdmin = account.role_bindings.some(
      (binding) =>
        binding?.org_id === orgId &&
        binding?.scope_kind === 'org' &&
        binding?.role?.system_key === 'org_admin'
    )
    return isAdmin ? 'org_admin' : 'org_read_only'
  }
  const legacy = (account?.roles ?? [])
    .filter((role) => role?.org_id === orgId)
    .map((role) => role?.role_type as string)
  return TOUR_ROLES.find((role) => legacy.includes(role)) ?? 'org_read_only'
}

export const tourUserFromAccount = (
  account: TAccount | undefined | null,
  org: TOrg | undefined | null
): TTourUser => ({
  role: tourRoleForOrg(account, org?.id),
  accountCreatedAt: account?.created_at ?? '',
  pendingJourneys: (account?.user_journeys ?? [])
    .filter(
      (journey) =>
        journey?.name !== PRODUCT_TOURS_JOURNEY &&
        journey?.steps?.some((step) => !step?.complete)
    )
    .map((journey) => journey.name),
  flags: Object.entries(org?.features ?? {})
    .filter(([, enabled]) => enabled)
    .map(([flag]) => flag),
})

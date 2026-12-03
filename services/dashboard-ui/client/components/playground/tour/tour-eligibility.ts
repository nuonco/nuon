import { stepsForRole, type TTour, type TTourRole } from './tour-schema'
import { hasSeenTour, type TTourProgress } from './tour-store'

export type TTourUser = {
  role: TTourRole
  accountCreatedAt: string
  completedJourneys: Record<string, string>
  flags: string[]
}

export type TTourContext = {
  user: TTourUser
  progress: TTourProgress
  now: Date
  autoStartedThisSession: boolean
}

export type TTourEligibility = { eligible: boolean; reason?: string }

const no = (reason: string): TTourEligibility => ({ eligible: false, reason })

const afterJourney = (tour: TTour) =>
  tour.trigger.after?.match(/^journey:([a-z_]+):complete$/)?.[1]

export const canSeeTour = (tour: TTour, user: TTourUser) =>
  stepsForRole(tour, user.role).length > 0 &&
  (tour.audience.flags ?? []).every((flag) => user.flags.includes(flag))

export const autoStartEligibility = (
  tour: TTour,
  { user, progress, now, autoStartedThisSession }: TTourContext
): TTourEligibility => {
  if (hasSeenTour(progress, tour)) return no('Already seen this version')
  if (stepsForRole(tour, user.role).length === 0)
    return no('No steps for this role')

  const missingFlag = (tour.audience.flags ?? []).find(
    (flag) => !user.flags.includes(flag)
  )
  if (missingFlag) return no(`Feature flag "${missingFlag}" is off`)

  const today = now.toISOString().slice(0, 10)
  if (tour.publishedAt > today)
    return no(`Not published until ${tour.publishedAt}`)
  if (tour.expiresAt && tour.expiresAt <= today)
    return no(`Expired on ${tour.expiresAt}`)

  const journey = afterJourney(tour)
  const journeyCompletedAt = journey
    ? user.completedJourneys[journey]
    : undefined
  if (journey && !journeyCompletedAt)
    return no(`Waiting for the ${journey} journey to finish`)

  if (tour.audience.newAccountsOnly) {
    const startedAfterLaunch =
      user.accountCreatedAt.slice(0, 10) >= tour.publishedAt ||
      (journeyCompletedAt ?? '').slice(0, 10) >= tour.publishedAt
    if (!startedAfterLaunch) return no('Account predates this tour')
  }

  if (autoStartedThisSession) return no('Another tour already ran this session')

  return { eligible: true }
}

export const nextAutoStartTour = (tours: TTour[], context: TTourContext) =>
  [...tours]
    .sort((a, b) => (a.kind === b.kind ? 0 : a.kind === 'intro' ? -1 : 1))
    .find((tour) => autoStartEligibility(tour, context).eligible)

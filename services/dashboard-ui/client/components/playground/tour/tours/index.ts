import type { TTour } from '../tour-schema'
import { validateTour } from '../validate-tour'
import appBranches from './app-branches.json'
import dashboardIntro from './dashboard-intro.json'
import groupApprovals from './group-approvals.json'

export type TTourPage = 'dashboard' | 'branches'

const load = (json: unknown) => {
  const { tour, errors } = validateTour(json)
  if (!tour) throw new Error(`Invalid tour: ${errors.join(', ')}`)
  return tour
}

export const TOURS: TTour[] = [
  load(dashboardIntro),
  load(appBranches),
  load(groupApprovals),
]

export const tourById = (id: string | null) =>
  TOURS.find((tour) => tour.id === id)

export const TOUR_PAGES: Record<string, TTourPage> = {
  '/:orgId': 'dashboard',
  '/:orgId/apps/:appId/branches/:branchId': 'branches',
}

export const pageForTour = (tour: TTour): TTourPage =>
  TOUR_PAGES[tour.trigger.route] ?? 'dashboard'

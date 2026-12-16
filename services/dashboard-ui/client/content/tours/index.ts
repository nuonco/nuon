import { validateTour, type TTour } from '@/lib/tours'
import appBranches from './app-branches.json'
import dashboardIntro from './dashboard-intro.json'
import fleetView from './fleet-view.json'
import groupApprovals from './group-approvals.json'

const load = (json: unknown) => {
  const { tour, errors } = validateTour(json)
  if (!tour) throw new Error(`Invalid tour: ${errors.join(', ')}`)
  return tour
}

export const TOURS: TTour[] = [
  load(dashboardIntro),
  load(appBranches),
  load(groupApprovals),
  load(fleetView),
]

export const tourById = (id: string | null) =>
  TOURS.find((tour) => tour.id === id)

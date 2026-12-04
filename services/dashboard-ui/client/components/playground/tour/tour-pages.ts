import type { TTour } from '@/lib/tours'

export type TTourPage = 'dashboard' | 'branches'

const TOUR_PAGES: Record<string, TTourPage> = {
  '/:orgId': 'dashboard',
  '/:orgId/apps/:appId/branches/:branchId': 'branches',
}

export const pageForTour = (tour: TTour): TTourPage =>
  TOUR_PAGES[tour.trigger.route] ?? 'dashboard'

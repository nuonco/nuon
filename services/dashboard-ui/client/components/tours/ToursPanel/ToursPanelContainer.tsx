import type { IPanel } from '@/components/surfaces/Panel'
import { TOURS } from '@/content/tours'
import { useSurfaces } from '@/hooks/use-surfaces'
import {
  canSeeTour,
  tourStore,
  useTourStore,
  type TTour,
  type TTourUser,
} from '@/lib/tours'
import { ToursPanel } from './ToursPanel'

export const toursForUser = (user: TTourUser) =>
  TOURS.filter((tour) => canSeeTour(tour, user))

export const ToursPanelContainer = ({
  user,
  ...props
}: IPanel & { user: TTourUser }) => {
  const { progress } = useTourStore()
  const { panels, removePanel } = useSurfaces()

  const start = (tour: TTour) => {
    panels.forEach((panel) => removePanel(panel.id))
    tourStore.start(tour.id)
  }

  return (
    <ToursPanel
      tours={toursForUser(user)}
      progress={progress}
      userRole={user.role}
      onStart={start}
      {...props}
    />
  )
}

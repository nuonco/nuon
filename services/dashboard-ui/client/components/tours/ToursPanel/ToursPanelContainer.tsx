import type { IPanel } from '@/components/surfaces/Panel'
import { useSurfaces } from '@/hooks/use-surfaces'
import { useTours } from '@/hooks/use-tours'
import type { TTour } from '@/lib/tours'
import { ToursPanel } from './ToursPanel'

export const ToursPanelContainer = (props: IPanel) => {
  const { tours, progress, role, start } = useTours()
  const { panels, removePanel } = useSurfaces()

  const onStart = (tour: TTour) => {
    panels.forEach((panel) => removePanel(panel.id))
    start(tour)
  }

  return (
    <ToursPanel
      tours={tours}
      progress={progress}
      userRole={role}
      onStart={onStart}
      {...props}
    />
  )
}

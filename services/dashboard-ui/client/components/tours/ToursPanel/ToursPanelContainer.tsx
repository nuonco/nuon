import { useEffect } from 'react'
import type { IPanel } from '@/components/surfaces/Panel'
import { useAuth } from '@/hooks/use-auth'
import { useSurfaces } from '@/hooks/use-surfaces'
import { useTours } from '@/hooks/use-tours'
import { trackEvent } from '@/lib/posthog-analytics'
import type { TTour } from '@/lib/tours'
import { ToursPanel } from './ToursPanel'

export const ToursPanelContainer = (props: IPanel) => {
  const { tours, progress, role, start } = useTours()
  const { panels, removePanel } = useSurfaces()
  const { user } = useAuth()

  useEffect(() => {
    if (!user) return
    trackEvent({
      event: 'product_tour_panel_open',
      status: 'ok',
      user,
      props: { tourCount: tours.length, role },
    })
  }, [])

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

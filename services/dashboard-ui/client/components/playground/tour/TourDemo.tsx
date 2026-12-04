import { useEffect, type ReactNode } from 'react'
import { Button } from '@/components/common/Button'
import { Text } from '@/components/common/Text'
import { TourPlayer } from '@/components/tours/TourPlayer'
import {
  hasSeenTour,
  type TTour,
  type TTourCloseReason,
  type TTourRole,
} from '@/lib/tours'
import { tourStore, useTourStore } from './tour-store'

const STATUS_COPY: Record<TTourCloseReason, string> = {
  completed: 'Finished',
  dismissed: 'Exited early',
}

export const LADLE_CARD_CLASSES =
  'fixed bottom-4 right-4 z-[60] flex items-center gap-3 rounded-lg border bg-background p-3 shadow-[0px_1px_2px_0px_rgba(0,0,0,0.08),0px_10px_32px_0px_rgba(0,0,0,0.08)]'

export interface ITourDemo {
  tour: TTour
  role: TTourRole
  autoStart?: boolean
  children: ReactNode
}

export const TourDemo = ({
  tour,
  role,
  autoStart = true,
  children,
}: ITourDemo) => {
  const { progress, activeTourId } = useTourStore()
  const isOpen = activeTourId === tour.id

  useEffect(() => {
    if (autoStart && !hasSeenTour(tourStore.getState().progress, tour)) {
      tourStore.start(tour.id)
    }
  }, [autoStart, tour])

  const status = progress[tour.id]?.status

  return (
    <>
      {children}
      <TourPlayer
        key={`${tour.id}-${role}`}
        tour={tour}
        role={role}
        isOpen={isOpen}
        onClose={(reason) => tourStore.finish(tour, reason)}
      />
      {!isOpen ? (
        <div className={LADLE_CARD_CLASSES}>
          <span className="flex flex-col">
            <Text variant="label" weight="strong">
              {tour.name}
            </Text>
            <Text variant="label" theme="neutral">
              {status ? STATUS_COPY[status] : 'Not started'}
            </Text>
          </span>
          <Button
            variant="secondary"
            size="sm"
            onClick={() => tourStore.start(tour.id)}
          >
            Replay tour
          </Button>
          <Button
            variant="ghost"
            size="sm"
            onClick={() => {
              tourStore.reset(tour.id)
              tourStore.start(tour.id)
            }}
          >
            Reset as first visit
          </Button>
        </div>
      ) : null}
    </>
  )
}

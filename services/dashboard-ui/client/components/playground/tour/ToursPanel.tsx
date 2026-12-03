import { Badge } from '@/components/common/Badge'
import { Button } from '@/components/common/Button'
import { Text } from '@/components/common/Text'
import { Panel, type IPanel } from '@/components/surfaces/Panel'
import { useSurfaces } from '@/hooks/use-surfaces'
import type { TTheme } from '@/types'
import type { TTourCloseReason } from './TourPlayer'
import { canSeeTour, type TTourUser } from './tour-eligibility'
import { stepsForRole, type TTour } from './tour-schema'
import { tourStore, useTourStore } from './tour-store'
import { TOURS } from './tours'

const STATUS: Record<
  TTourCloseReason | 'new',
  { label: string; theme: TTheme }
> = {
  new: { label: 'New', theme: 'info' },
  completed: { label: 'Finished', theme: 'success' },
  dismissed: { label: 'Exited early', theme: 'warn' },
}

export const toursForUser = (user: TTourUser) =>
  TOURS.filter((tour) => canSeeTour(tour, user))

export interface IToursPanel extends IPanel {
  user: TTourUser
}

export const ToursPanel = ({ user, ...props }: IToursPanel) => {
  const { progress } = useTourStore()
  const { panels, removePanel } = useSurfaces()

  const start = (tour: TTour) => {
    panels.forEach((panel) => removePanel(panel.id))
    tourStore.start(tour.id)
  }

  return (
    <Panel heading="Product tours" {...props}>
      <div className="flex flex-col gap-4">
        <Text variant="subtext" theme="neutral">
          Pick a tour. We'll take you to the right page and start it.
        </Text>
        <div className="flex flex-col divide-y rounded-lg border">
          {toursForUser(user).map((tour) => {
            const status = STATUS[progress[tour.id]?.status ?? 'new']
            const stepCount = stepsForRole(tour, user.role).length
            return (
              <div
                key={tour.id}
                className="flex items-start justify-between gap-4 p-4"
              >
                <span className="flex flex-col gap-1">
                  <span className="flex items-center gap-2">
                    <Text weight="strong">{tour.name}</Text>
                    <Badge size="sm" theme={status.theme}>
                      {status.label}
                    </Badge>
                  </span>
                  {tour.description ? (
                    <Text variant="subtext" theme="neutral">
                      {tour.description}
                    </Text>
                  ) : null}
                  <Text variant="label" theme="neutral">
                    {stepCount} {stepCount === 1 ? 'step' : 'steps'}
                  </Text>
                </span>
                <Button
                  size="sm"
                  variant={progress[tour.id] ? 'secondary' : 'primary'}
                  onClick={() => start(tour)}
                >
                  {progress[tour.id] ? 'Replay' : 'Start'}
                </Button>
              </div>
            )
          })}
        </div>
      </div>
    </Panel>
  )
}

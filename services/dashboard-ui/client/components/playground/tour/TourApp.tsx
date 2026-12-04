import { useEffect, useState, type ReactNode } from 'react'
import { Badge } from '@/components/common/Badge'
import { Button } from '@/components/common/Button'
import { Icon } from '@/components/common/Icon'
import { Text } from '@/components/common/Text'
import { UserPreferencesPanel } from '@/components/users/UserPreferencesPanel'
import { useSurfaces } from '@/hooks/use-surfaces'
import { TourPlayer } from '@/components/tours/TourPlayer'
import { ToursPanelComponent } from '@/components/tours/ToursPanel'
import { TOURS, tourById } from '@/content/tours'
import {
  autoStartEligibility,
  nextAutoStartTour,
  visibleTours,
  type TTourUser,
} from '@/lib/tours'
import { TourSearchModal } from './TourSearchModal'
import { pageForTour, type TTourPage } from './tour-pages'
import { tourStore, useTourStore } from './tour-store'

const PAGE_LABELS: Record<TTourPage, string> = {
  dashboard: 'Dashboard',
  branches: 'App branch',
}

const CARD_CLASSES =
  'fixed bottom-4 right-4 z-[60] w-[26rem] flex flex-col gap-3 rounded-lg border bg-background p-3 shadow-[0px_1px_2px_0px_rgba(0,0,0,0.08),0px_10px_32px_0px_rgba(0,0,0,0.08)]'

const toursOnPage = (page: TTourPage) =>
  TOURS.filter((tour) => pageForTour(tour) === page)

export interface ITourApp {
  user: TTourUser
  now: Date
  pages: Record<TTourPage, ReactNode>
}

export const TourApp = ({ user, now, pages }: ITourApp) => {
  const { activeTourId, progress, autoStartedThisSession } = useTourStore()
  const { addPanel, addModal, panels, removePanel } = useSurfaces()
  const [page, setPage] = useState<TTourPage>('dashboard')
  const activeTour = tourById(activeTourId)
  const tourPage = activeTour ? pageForTour(activeTour) : null

  useEffect(() => {
    if (tourPage) setPage(tourPage)
  }, [tourPage])

  useEffect(() => {
    if (activeTourId) return
    const tour = nextAutoStartTour(toursOnPage(page), {
      user,
      progress,
      now,
      autoStartedThisSession,
    })
    if (tour) tourStore.autoStart(tour.id)
  }, [page, user, now, progress, autoStartedThisSession, activeTourId])

  const openPreferences = () =>
    addPanel(
      <UserPreferencesPanel
        onOpenTours={() =>
          addPanel(
            <ToursPanelComponent
              tours={visibleTours(TOURS, user)}
              progress={tourStore.getState().progress}
              userRole={user.role}
              onStart={(tour) => {
                panels.forEach((panel) => removePanel(panel.id))
                tourStore.start(tour.id)
              }}
            />
          )
        }
      />
    )

  return (
    <>
      <div key={page} className="h-full">
        {pages[page]}
      </div>
      {activeTour ? (
        <TourPlayer
          key={`${activeTour.id}-${user.role}`}
          tour={activeTour}
          role={user.role}
          isOpen={tourPage === page}
          onClose={(reason) => tourStore.finish(activeTour, reason)}
        />
      ) : (
        <div className={CARD_CLASSES}>
          <span className="flex items-center justify-between">
            <Text variant="label" weight="strong">
              Ladle controls · {PAGE_LABELS[page]}
            </Text>
            <Button
              variant="ghost"
              size="sm"
              onClick={() =>
                setPage((p) => (p === 'dashboard' ? 'branches' : 'dashboard'))
              }
            >
              Go to{' '}
              {PAGE_LABELS[page === 'dashboard' ? 'branches' : 'dashboard']}
            </Button>
          </span>

          <div className="flex flex-col gap-1.5">
            <Text variant="label" theme="neutral">
              Auto-start on this page
            </Text>
            {toursOnPage(page).map((tour) => {
              const result = autoStartEligibility(tour, {
                user,
                progress,
                now,
                autoStartedThisSession,
              })
              return (
                <span
                  key={tour.id}
                  className="flex items-center justify-between gap-2"
                >
                  <span className="flex flex-col min-w-0">
                    <Text variant="label" weight="strong">
                      {tour.name}
                    </Text>
                    <Text variant="label" theme="neutral">
                      {result.eligible ? 'Will start' : result.reason}
                    </Text>
                  </span>
                  <Badge
                    size="sm"
                    theme={tour.kind === 'intro' ? 'info' : 'brand'}
                  >
                    {tour.kind}
                  </Badge>
                </span>
              )
            })}
          </div>

          <div className="flex flex-wrap items-center gap-2 border-t pt-3">
            <Button variant="secondary" size="sm" onClick={openPreferences}>
              <Icon variant="GearIcon" />
              Preferences
            </Button>
            <Button
              variant="secondary"
              size="sm"
              onClick={() => addModal(<TourSearchModal user={user} />)}
            >
              <Icon variant="MagnifyingGlassIcon" />
              Search
            </Button>
            <Button
              variant="ghost"
              size="sm"
              onClick={() => tourStore.newSession()}
            >
              New session
            </Button>
            <Button
              variant="ghost"
              size="sm"
              onClick={() => tourStore.clearAll()}
            >
              Forget all tours
            </Button>
          </div>
        </div>
      )}
    </>
  )
}

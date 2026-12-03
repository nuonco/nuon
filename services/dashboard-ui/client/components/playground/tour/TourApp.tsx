import { useEffect, useState, type ReactNode } from 'react'
import { Button } from '@/components/common/Button'
import { Icon } from '@/components/common/Icon'
import { Text } from '@/components/common/Text'
import { UserPreferencesPanel } from '@/components/users/UserPreferencesPanel'
import { useSurfaces } from '@/hooks/use-surfaces'
import { LADLE_CARD_CLASSES } from './TourDemo'
import { TourPlayer } from './TourPlayer'
import { ToursPanel } from './ToursPanel'
import { TourSearchModal } from './TourSearchModal'
import type { TTourRole } from './tour-schema'
import { tourStore, useTourStore } from './tour-store'
import { pageForTour, tourById, type TTourPage } from './tours'

const PAGE_LABELS: Record<TTourPage, string> = {
  dashboard: 'Dashboard',
  branches: 'App branch',
}

export interface ITourApp {
  role: TTourRole
  pages: Record<TTourPage, ReactNode>
}

export const TourApp = ({ role, pages }: ITourApp) => {
  const { activeTourId } = useTourStore()
  const { addPanel, addModal } = useSurfaces()
  const [page, setPage] = useState<TTourPage>('dashboard')
  const activeTour = tourById(activeTourId)
  const tourPage = activeTour ? pageForTour(activeTour) : null

  useEffect(() => {
    if (tourPage) setPage(tourPage)
  }, [tourPage])

  const openPreferences = () =>
    addPanel(
      <UserPreferencesPanel
        onOpenTours={() => addPanel(<ToursPanel role={role} />)}
      />
    )

  return (
    <>
      <div key={page} className="h-full">
        {pages[page]}
      </div>
      {activeTour ? (
        <TourPlayer
          key={`${activeTour.id}-${role}`}
          tour={activeTour}
          role={role}
          isOpen={tourPage === page}
          onClose={(reason) => tourStore.finish(activeTour, reason)}
        />
      ) : (
        <div className={LADLE_CARD_CLASSES}>
          <span className="flex flex-col">
            <Text variant="label" weight="strong">
              Ladle controls
            </Text>
            <Text variant="label" theme="neutral">
              On {PAGE_LABELS[page]}
            </Text>
          </span>
          <Button
            variant="ghost"
            size="sm"
            onClick={() =>
              setPage((p) => (p === 'dashboard' ? 'branches' : 'dashboard'))
            }
          >
            Go to {PAGE_LABELS[page === 'dashboard' ? 'branches' : 'dashboard']}
          </Button>
          <Button variant="secondary" size="sm" onClick={openPreferences}>
            <Icon variant="GearIcon" />
            Preferences
          </Button>
          <Button
            variant="secondary"
            size="sm"
            onClick={() => addModal(<TourSearchModal role={role} />)}
          >
            <Icon variant="MagnifyingGlassIcon" />
            Search
          </Button>
        </div>
      )}
    </>
  )
}

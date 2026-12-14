import {
  createContext,
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
  type ReactNode,
} from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { matchPath, useLocation, useNavigate } from 'react-router'
import { Text } from '@/components/common/Text'
import { Toast } from '@/components/surfaces/Toast'
import { TourPlayer } from '@/components/tours/TourPlayer'
import { TOURS, tourById } from '@/content/tours'
import { useAuth } from '@/hooks/use-auth'
import { useOrg } from '@/hooks/use-org'
import { useToast } from '@/hooks/use-toast'
import { getAccount } from '@/lib'
import { trackEvent } from '@/lib/posthog-analytics'
import {
  mergeTourProgress,
  nextAutoStartTour,
  applyTourEvent,
  readTourProgress,
  resolveTourPath,
  startTourSession,
  tourRouteParams,
  tourSessionProps,
  tourUserFromAccount,
  visibleTours,
  type TTour,
  type TTourCloseMethod,
  type TTourCloseReason,
  type TTourPlayerEvent,
  type TTourProgress,
  type TTourRole,
  type TTourSession,
} from '@/lib/tours'
import {
  hasAutoStartedThisSession,
  markAutoStartedThisSession,
  readCachedTourProgress,
  saveTourProgress,
  writeCachedTourProgress,
} from '@/lib/tours/save-tour-progress'

export const PRODUCT_TOURS_FLAG = 'product-tours'

const AUTO_START_DELAY_MS = 800

export interface ITourContext {
  isEnabled: boolean
  tours: TTour[]
  progress: TTourProgress
  role: TTourRole
  start: (tour: TTour) => void
}

export const TourContext = createContext<ITourContext | undefined>(undefined)

const matchesRoute = (tour: TTour, pathname: string) =>
  !!matchPath({ path: tour.trigger.route, end: true }, pathname)

const missingResource = (tour: TTour) => {
  const params = tourRouteParams(tour)
  if (params.includes('branchId')) return 'an app branch'
  if (params.includes('installId')) return 'an install'
  return 'an app'
}

export const TourProvider = ({ children }: { children: ReactNode }) => {
  const { org } = useOrg()
  const { user } = useAuth()
  const isEnabled = !!org?.features?.[PRODUCT_TOURS_FLAG]
  const { pathname } = useLocation()
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const { addToast } = useToast()

  const { data: account } = useQuery({
    queryKey: ['account'],
    queryFn: getAccount,
    staleTime: 60_000,
    enabled: isEnabled,
  })

  const [sessionProgress, setSessionProgress] = useState<TTourProgress>({})
  const [activeTourId, setActiveTourId] = useState<string | null>(null)
  const [pendingTourId, setPendingTourId] = useState<string | null>(null)

  const tourUser = useMemo(
    () => tourUserFromAccount(account, org),
    [account, org]
  )
  const tours = useMemo(
    () => (isEnabled ? visibleTours(TOURS, tourUser) : []),
    [isEnabled, tourUser]
  )
  const progress = useMemo(
    () =>
      mergeTourProgress(
        readTourProgress(account),
        readCachedTourProgress(account?.id),
        sessionProgress
      ),
    [account, sessionProgress]
  )

  const track = useCallback(
    (event: string, tour: TTour, props: Record<string, unknown> = {}) => {
      if (!user) return
      trackEvent({
        event,
        status: 'ok',
        user,
        props: {
          tour_id: tour.id,
          tour_version: tour.version,
          role: tourUser.role,
          ...props,
        },
      })
    },
    [user, tourUser.role]
  )

  const sessionRef = useRef<TTourSession | null>(null)
  const progressRef = useRef(progress)
  progressRef.current = progress

  const open = useCallback(
    (tour: TTour, trigger: 'auto' | 'manual') => {
      const isReplay = !!progressRef.current[tour.id]
      sessionRef.current = startTourSession(Date.now(), isReplay)
      setActiveTourId(tour.id)
      track('product_tour_started', tour, {
        trigger,
        kind: tour.kind,
        is_replay: isReplay,
      })
    },
    [track]
  )

  const onPlayerEvent = useCallback(
    (tour: TTour, event: TTourPlayerEvent) => {
      const session = sessionRef.current
      if (!session) return
      applyTourEvent(session, event)
      const { type, ...step } = event
      track(`product_tour_${type}`, tour, step)
    },
    [track]
  )

  useEffect(() => {
    if (!isEnabled || !account || activeTourId || pendingTourId) return
    const timeout = setTimeout(() => {
      const tour = nextAutoStartTour(
        tours.filter((t) => matchesRoute(t, pathname)),
        {
          user: tourUser,
          progress,
          now: new Date(),
          autoStartedThisSession: hasAutoStartedThisSession(),
        }
      )
      if (!tour) return
      markAutoStartedThisSession()
      open(tour, 'auto')
    }, AUTO_START_DELAY_MS)
    return () => clearTimeout(timeout)
  }, [
    isEnabled,
    account,
    activeTourId,
    pendingTourId,
    tours,
    pathname,
    tourUser,
    progress,
    open,
  ])

  useEffect(() => {
    const pending = tourById(pendingTourId)
    if (!pending || !matchesRoute(pending, pathname)) return
    setPendingTourId(null)
    open(pending, 'manual')
  }, [pendingTourId, pathname, open])

  const activeTour = tourById(activeTourId)

  useEffect(() => {
    if (!activeTour || matchesRoute(activeTour, pathname)) return
    setActiveTourId(null)
    const session = sessionRef.current
    sessionRef.current = null
    if (session) {
      track('product_tour_dismissed', activeTour, {
        ...tourSessionProps(session, Date.now()),
        is_replay: session.isReplay,
        method: 'route_change',
      })
    }
  }, [activeTour, pathname, track])

  const start = useCallback(
    async (tour: TTour) => {
      if (matchesRoute(tour, pathname)) {
        open(tour, 'manual')
        return
      }
      if (!org?.id) return
      const path = await resolveTourPath(tour, {
        orgId: org.id,
        pathname,
      }).catch(() => null)
      if (!path) {
        track('product_tour_start_blocked', tour, {
          reason: tourRouteParams(tour).includes('branchId')
            ? 'no_app_branch'
            : 'no_app',
        })
        addToast(
          <Toast heading="Tour unavailable" theme="warn">
            <Text>
              {tour.name} needs {missingResource(tour)}. Create one, then start
              the tour again.
            </Text>
          </Toast>
        )
        return
      }
      setPendingTourId(tour.id)
      navigate(path)
    },
    [pathname, org?.id, navigate, open, addToast, track]
  )

  const finish = useCallback(
    (tour: TTour, status: TTourCloseReason, method: TTourCloseMethod) => {
      const entry = { [tour.id]: { version: tour.version, status } }
      setActiveTourId(null)
      setSessionProgress((current) => ({ ...current, ...entry }))
      writeCachedTourProgress(account?.id, {
        ...readCachedTourProgress(account?.id),
        ...entry,
      })
      const session = sessionRef.current
      sessionRef.current = null
      if (session) {
        const props = {
          ...tourSessionProps(session, Date.now()),
          is_replay: session.isReplay,
          method,
        }
        if (status === 'completed' && props.stepsShown === 0) {
          track('product_tour_unavailable', tour, {
            reason: 'no_target_found',
            stepsSkipped: props.stepsSkipped,
            isReplay: session.isReplay,
          })
        } else {
          track(
            status === 'completed'
              ? 'product_tour_completed'
              : 'product_tour_dismissed',
            tour,
            props
          )
        }
      }
      saveTourProgress(account, entry)
        .then((updated) => queryClient.setQueryData(['account'], updated))
        .catch((error) =>
          console.warn('product tour progress was not saved', error)
        )
    },
    [account, queryClient, track]
  )

  const value = useMemo<ITourContext>(
    () => ({
      isEnabled,
      tours,
      progress,
      role: tourUser.role,
      start,
    }),
    [isEnabled, tours, progress, tourUser.role, start]
  )

  return (
    <TourContext.Provider value={value}>
      {children}
      {isEnabled && activeTour ? (
        <TourPlayer
          key={activeTour.id}
          tour={activeTour}
          role={tourUser.role}
          isOpen={matchesRoute(activeTour, pathname)}
          onClose={(reason, method) => finish(activeTour, reason, method)}
          onEvent={(event) => onPlayerEvent(activeTour, event)}
        />
      ) : null}
    </TourContext.Provider>
  )
}

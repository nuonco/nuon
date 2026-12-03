import { useSyncExternalStore } from 'react'
import type { TTourCloseReason } from './TourPlayer'
import type { TTour } from './tour-schema'

const STORAGE_KEY = 'nuon-playground-tour-progress'

export type TTourProgress = Record<
  string,
  { version: number; status: TTourCloseReason }
>

type TTourState = {
  progress: TTourProgress
  activeTourId: string | null
  autoStartedThisSession: boolean
}

const read = (): TTourProgress => {
  try {
    return JSON.parse(localStorage.getItem(STORAGE_KEY) ?? '{}')
  } catch {
    return {}
  }
}

let state: TTourState = {
  progress: read(),
  activeTourId: null,
  autoStartedThisSession: false,
}
const listeners = new Set<() => void>()

const set = (next: TTourState) => {
  state = next
  localStorage.setItem(STORAGE_KEY, JSON.stringify(next.progress))
  listeners.forEach((listener) => listener())
}

export const tourStore = {
  subscribe: (listener: () => void) => {
    listeners.add(listener)
    return () => {
      listeners.delete(listener)
    }
  },
  getState: () => state,
  start: (tourId: string) => set({ ...state, activeTourId: tourId }),
  autoStart: (tourId: string) =>
    set({ ...state, activeTourId: tourId, autoStartedThisSession: true }),
  newSession: () => set({ ...state, autoStartedThisSession: false }),
  clearAll: () =>
    set({ progress: {}, activeTourId: null, autoStartedThisSession: false }),
  finish: (tour: TTour, status: TTourCloseReason) =>
    set({
      ...state,
      activeTourId: null,
      progress: {
        ...state.progress,
        [tour.id]: { version: tour.version, status },
      },
    }),
  reset: (tourId: string) => {
    const { [tourId]: _removed, ...progress } = state.progress
    set({ ...state, progress })
  },
}

export const useTourStore = () =>
  useSyncExternalStore(tourStore.subscribe, tourStore.getState)

export const hasSeenTour = (progress: TTourProgress, tour: TTour) =>
  (progress[tour.id]?.version ?? 0) >= tour.version

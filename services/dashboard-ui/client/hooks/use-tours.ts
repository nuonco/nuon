import { useContext } from 'react'
import { TourContext, type ITourContext } from '@/providers/tour-provider'

const DISABLED: ITourContext = {
  isEnabled: false,
  tours: [],
  progress: {},
  role: 'org_read_only',
  startBlocker: () => undefined,
  start: () => undefined,
}

export function useTours(): ITourContext {
  return useContext(TourContext) ?? DISABLED
}

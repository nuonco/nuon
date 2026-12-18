import { useEffect, useState } from 'react'
import {
  readFleetBranchOrder,
  writeFleetBranchOrder,
} from '@/components/fleet/ReorderFleetBranches/fleet-branch-order'

export function useFleetBranchOrder(appId?: string) {
  const [order, setOrder] = useState<string[]>(() => readFleetBranchOrder(appId))

  useEffect(() => {
    setOrder(readFleetBranchOrder(appId))
  }, [appId])

  const saveOrder = (next: string[]) => {
    setOrder(next)
    if (appId) writeFleetBranchOrder(appId, next)
  }

  return [order, saveOrder] as const
}

import type { TAppFleetInstall } from '@/types'
import { SelectableFleetInstalls } from './SelectableFleetInstalls'

export interface IFleetGroupInstalls {
  installs: TAppFleetInstall[]
  orgId?: string
  appId?: string
  labelColors?: Record<string, string>
  isLoading?: boolean
  isLoadingMore?: boolean
  onLoadMore?: () => void
  branchId?: string
  branchName?: string
  currentGroup?: string
  onBulkMove?: (installs: TAppFleetInstall[]) => void
}

export const FleetGroupInstalls = ({
  installs,
  orgId,
  appId,
  labelColors,
  isLoading,
  isLoadingMore,
  onLoadMore,
  branchId,
  branchName,
  currentGroup,
  onBulkMove,
}: IFleetGroupInstalls) => (
  <SelectableFleetInstalls
    installs={installs}
    orgId={orgId}
    appId={appId}
    labelColors={labelColors}
    showLabels={false}
    isLoading={isLoading}
    isLoadingMore={isLoadingMore}
    onLoadMore={onLoadMore}
    branchId={branchId}
    branchName={branchName}
    currentGroup={currentGroup}
    onBulkMove={onBulkMove}
  />
)

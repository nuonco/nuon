import { Button } from '@/components/common/Button'
import { BulkMoveInstallGroupContainer } from '@/components/fleet/BulkMoveInstallGroup'
import { useSurfaces } from '@/hooks/use-surfaces'
import type { TAppFleetInstall } from '@/types'
import { FleetInstallsTable } from './FleetInstallsTable'

export interface ISelectableFleetInstalls {
  installs: TAppFleetInstall[]
  orgId?: string
  appId?: string
  labelColors?: Record<string, string>
  showLabels?: boolean
  isLoading?: boolean
  isLoadingMore?: boolean
  onLoadMore?: () => void
  branchId?: string
  branchName?: string
  currentGroup?: string
  onBulkMove?: (installs: TAppFleetInstall[]) => void
}

export const SelectableFleetInstalls = ({
  installs,
  orgId,
  appId,
  labelColors,
  showLabels = true,
  isLoading,
  isLoadingMore,
  onLoadMore,
  branchId,
  branchName,
  currentGroup,
  onBulkMove,
}: ISelectableFleetInstalls) => {
  const { addModal } = useSurfaces()
  const selectable = !!branchId && !!appId

  const openBulkMove = (
    selectedRows: TAppFleetInstall[],
    clearSelection: () => void
  ) => {
    if (!selectedRows.length) return
    if (onBulkMove) {
      onBulkMove(selectedRows)
      return
    }
    if (!appId || !branchId) return
    addModal(
      <BulkMoveInstallGroupContainer
        appId={appId}
        branchId={branchId}
        branchName={branchName}
        currentGroup={currentGroup}
        installs={selectedRows}
        onSuccess={clearSelection}
      />
    )
  }

  return (
    <div className="flex flex-col gap-2">
      <FleetInstallsTable
        installs={installs}
        orgId={orgId}
        appId={appId}
        labelColors={labelColors}
        showLabels={showLabels}
        isLoading={isLoading}
        selectable={selectable}
        getRowId={(row) => row.id ?? ''}
        selectionActions={({ selectedRows, clearSelection }) => (
          <Button
            variant="secondary"
            onClick={() => openBulkMove(selectedRows, clearSelection)}
          >
            Move to group
          </Button>
        )}
      />
      {onLoadMore ? (
        <div className="flex justify-center">
          <Button onClick={onLoadMore} disabled={isLoadingMore}>
            {isLoadingMore ? 'Loading…' : 'Load more'}
          </Button>
        </div>
      ) : null}
    </div>
  )
}

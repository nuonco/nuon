import { useEffect, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Button, type IButtonAsButton } from '@/components/common/Button'
import { Icon } from '@/components/common/Icon'
import { useApp } from '@/hooks/use-app'
import { useOrg } from '@/hooks/use-org'
import { useSurfaces } from '@/hooks/use-surfaces'
import { getAppFleet } from '@/lib'
import type { IModal } from '@/components/surfaces/Modal'
import {
  fleetBranchOrderId,
  fleetBranchOrderLabel,
  mergeFleetBranchOrder,
} from './fleet-branch-order'
import {
  ReorderFleetBranchesModal,
  type TReorderFleetBranch,
} from './ReorderFleetBranchesModal'

const toReorderItems = (
  branches: { id?: string | null; name?: string | null }[] = [],
  order: string[]
): TReorderFleetBranch[] =>
  mergeFleetBranchOrder(branches, order).map((branch) => ({
    id: fleetBranchOrderId(branch),
    name: fleetBranchOrderLabel(branch),
  }))

export interface IReorderFleetBranchesContainer extends Omit<IModal, 'onSubmit'> {
  order: string[]
  onSave: (order: string[]) => void
}

export const ReorderFleetBranchesContainer = ({
  order,
  onSave,
  ...props
}: IReorderFleetBranchesContainer) => {
  const { org } = useOrg()
  const { app } = useApp()
  const { removeModal } = useSurfaces()

  const { data: fleet, isLoading } = useQuery({
    queryKey: ['app-fleet', org?.id, app?.id, {}],
    queryFn: () => getAppFleet({ orgId: org!.id, appId: app!.id }),
    enabled: !!org?.id && !!app?.id,
  })

  const [branches, setBranches] = useState<TReorderFleetBranch[]>(() =>
    toReorderItems(fleet?.branches, order)
  )

  useEffect(() => {
    if (!fleet?.branches) return
    setBranches(toReorderItems(fleet.branches, order))
  }, [fleet?.branches, order])

  return (
    <ReorderFleetBranchesModal
      branches={branches}
      isLoading={isLoading}
      onOrderChange={setBranches}
      onConfirm={() => {
        onSave(branches.map((branch) => branch.id))
        removeModal(props.modalId)
      }}
      {...props}
    />
  )
}

export interface IReorderFleetBranchesButton
  extends Omit<IButtonAsButton, 'children' | 'onClick'> {
  order: string[]
  onSave: (order: string[]) => void
}

export const ReorderFleetBranchesButton = ({
  order,
  onSave,
  ...props
}: IReorderFleetBranchesButton) => {
  const { addModal } = useSurfaces()

  return (
    <Button
      variant="secondary"
      {...props}
      onClick={() =>
        addModal(
          <ReorderFleetBranchesContainer order={order} onSave={onSave} />
        )
      }
    >
      <Icon variant="SortAscendingIcon" size={16} />
      Reorder branches
    </Button>
  )
}

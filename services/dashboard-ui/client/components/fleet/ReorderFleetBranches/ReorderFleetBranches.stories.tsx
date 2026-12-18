export default {
  title: 'Features / Fleet / Reorder branches',
}

import { useState } from 'react'
import { ModalStory } from '@/components/__stories__/helpers'
import { FLEET_NONE } from '@/lib'
import { ReorderFleetBranchesModal, type TReorderFleetBranch } from './ReorderFleetBranchesModal'

const initialBranches: TReorderFleetBranch[] = [
  { id: 'br-main', name: 'main' },
  { id: 'br-release', name: 'release/2.x' },
  { id: 'br-preview', name: 'preview' },
  { id: FLEET_NONE, name: 'Not on a branch' },
]

const InteractiveModal = () => {
  const [branches, setBranches] = useState(initialBranches)

  return (
    <ReorderFleetBranchesModal
      branches={branches}
      onOrderChange={setBranches}
      onConfirm={() => undefined}
    />
  )
}

export const Default = () => (
  <ModalStory label="Open reorder modal">
    <InteractiveModal />
  </ModalStory>
)

export const Loading = () => (
  <ModalStory label="Open loading modal">
    <ReorderFleetBranchesModal
      branches={[]}
      isLoading
      onOrderChange={() => undefined}
      onConfirm={() => undefined}
    />
  </ModalStory>
)

export const TooFewBranches = () => (
  <ModalStory label="Open with one branch">
    <ReorderFleetBranchesModal
      branches={[{ id: 'br-main', name: 'main' }]}
      onOrderChange={() => undefined}
      onConfirm={() => undefined}
    />
  </ModalStory>
)

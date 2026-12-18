export default {
  title: 'Features / Fleet / Bulk move install group',
}

import { useState } from 'react'
import { ModalStory } from '@/components/__stories__/helpers'
import type { IModal } from '@/components/surfaces/Modal'
import type { TAppBranchInstallGroup, TAppFleetInstall } from '@/types'
import {
  BulkMoveInstallGroupModal,
  type TBulkMoveMode,
} from './BulkMoveInstallGroupModal'

const noop = () => {}

const installs: TAppFleetInstall[] = [
  {
    id: 'inst-acme-west-00000000001',
    name: 'acme-west',
    app_branch_id: 'branch-main',
    app_branch_group: 'canary',
    labels: { env: 'stage', region: 'us-west-2' },
  },
  {
    id: 'inst-acme-east-00000000002',
    name: 'acme-east',
    app_branch_id: 'branch-main',
    app_branch_group: 'canary',
    labels: { env: 'stage', region: 'us-east-1' },
  },
  {
    id: 'inst-acme-eu-0000000000003',
    name: 'acme-eu',
    app_branch_id: 'branch-main',
    app_branch_group: 'canary',
    labels: { env: 'stage', region: 'eu-west-1' },
  },
]

const groups: TAppBranchInstallGroup[] = [
  {
    id: 'group-canary',
    name: 'canary',
    label_selector: { match_labels: { tier: 'canary' } },
  },
  {
    id: 'group-production',
    name: 'production',
    default: true,
    label_selector: { match_labels: { env: 'prod' } },
  },
  {
    id: 'group-internal',
    name: 'internal',
  },
]

const manyInstalls: TAppFleetInstall[] = Array.from({ length: 12 }, (_, i) => ({
  id: `inst-acme-bulk-${String(i).padStart(14, '0')}`,
  name: `acme-bulk-${i + 1}`,
  app_branch_id: 'branch-main',
  app_branch_group: 'canary',
  labels: { env: 'stage' },
}))

const InteractiveModal = ({
  storyInstalls = installs,
  currentGroup = 'canary',
  availableGroups = groups,
  initialMode = 'existing' as TBulkMoveMode,
  initialTarget = '',
  initialName = '',
  isPending = false,
  isLoading = false,
  loadFailed = false,
  ...props
}: IModal & {
  storyInstalls?: TAppFleetInstall[]
  currentGroup?: string
  availableGroups?: TAppBranchInstallGroup[]
  initialMode?: TBulkMoveMode
  initialTarget?: string
  initialName?: string
  isPending?: boolean
  isLoading?: boolean
  loadFailed?: boolean
}) => {
  const [mode, setMode] = useState<TBulkMoveMode>(initialMode)
  const [targetGroup, setTargetGroup] = useState(initialTarget)
  const [newGroupName, setNewGroupName] = useState(initialName)

  return (
    <BulkMoveInstallGroupModal
      installs={storyInstalls}
      branchName="main"
      currentGroup={currentGroup}
      groups={availableGroups}
      mode={mode}
      targetGroup={targetGroup}
      newGroupName={newGroupName}
      isPending={isPending}
      isLoading={isLoading}
      loadFailed={loadFailed}
      onModeChange={setMode}
      onSelectGroup={setTargetGroup}
      onNewGroupNameChange={setNewGroupName}
      onConfirm={noop}
      {...props}
    />
  )
}

export const ExistingGroup = () => (
  <ModalStory label="Move 3 installs to an existing group">
    <InteractiveModal />
  </ModalStory>
)

export const ExistingGroupSelected = () => (
  <ModalStory label="Production already selected">
    <InteractiveModal initialTarget="production" />
  </ModalStory>
)

export const CreateGroup = () => (
  <ModalStory label="Create a new group and move">
    <InteractiveModal initialMode="create" />
  </ModalStory>
)

export const CreateGroupNamed = () => (
  <ModalStory label="New group name filled in">
    <InteractiveModal initialMode="create" initialName="early-access" />
  </ModalStory>
)

export const Pending = () => (
  <ModalStory label="Move in progress">
    <InteractiveModal initialTarget="production" isPending />
  </ModalStory>
)

export const LoadingGroups = () => (
  <ModalStory label="Loading install groups">
    <InteractiveModal isLoading />
  </ModalStory>
)

export const LoadFailed = () => (
  <ModalStory label="Groups failed to load">
    <InteractiveModal loadFailed />
  </ModalStory>
)

export const OnlyCurrentGroup = () => (
  <ModalStory label="No other groups — create path">
    <InteractiveModal
      availableGroups={[groups[0]]}
      initialMode="create"
    />
  </ModalStory>
)

export const ManyInstalls = () => (
  <ModalStory label="More than 8 selected installs">
    <InteractiveModal storyInstalls={manyInstalls} initialTarget="internal" />
  </ModalStory>
)

export const Ungrouped = () => (
  <ModalStory label="Installs with no current group">
    <InteractiveModal
      currentGroup=""
      storyInstalls={installs.map((install) => ({
        ...install,
        app_branch_group: undefined,
      }))}
    />
  </ModalStory>
)

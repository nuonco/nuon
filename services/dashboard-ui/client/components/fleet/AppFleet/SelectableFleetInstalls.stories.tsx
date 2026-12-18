export default {
  title: 'Features / Fleet / Selectable installs',
}

import { useState } from 'react'
import { Card } from '@/components/common/Card'
import { Text } from '@/components/common/Text'
import { ModalStory } from '@/components/__stories__/helpers'
import { useSurfaces } from '@/hooks/use-surfaces'
import type { TAppBranchInstallGroup, TAppFleetInstall } from '@/types'
import { appFleet } from './AppFleet.fixtures'
import { SelectableFleetInstalls } from './SelectableFleetInstalls'
import {
  BulkMoveInstallGroupModal,
  type TBulkMoveMode,
} from '../BulkMoveInstallGroup'

const canaryInstalls =
  (appFleet.branches?.[0]?.groups?.[0]?.installs as TAppFleetInstall[]) ?? []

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

const StoryBulkMoveModal = ({
  selected,
}: {
  selected: TAppFleetInstall[]
}) => {
  const [mode, setMode] = useState<TBulkMoveMode>('existing')
  const [targetGroup, setTargetGroup] = useState('')
  const [newGroupName, setNewGroupName] = useState('')

  return (
    <BulkMoveInstallGroupModal
      installs={selected}
      branchName="main"
      currentGroup="canary"
      groups={groups}
      mode={mode}
      targetGroup={targetGroup}
      newGroupName={newGroupName}
      isPending={false}
      isLoading={false}
      loadFailed={false}
      onModeChange={setMode}
      onSelectGroup={setTargetGroup}
      onNewGroupNameChange={setNewGroupName}
      onConfirm={() => undefined}
    />
  )
}

const SelectableWithModal = () => {
  const { addModal } = useSurfaces()

  return (
    <Card className="!gap-4">
      <Text variant="subtext" theme="neutral">
        Select installs in a group, then Move to group. Choose an existing
        group or create a new one.
      </Text>
      <SelectableFleetInstalls
        installs={canaryInstalls}
        orgId="org-1"
        appId="app-1"
        branchId="brmain"
        branchName="main"
        currentGroup="canary"
        onBulkMove={(selected) =>
          addModal(<StoryBulkMoveModal selected={selected} />)
        }
      />
    </Card>
  )
}

export const Default = () => <SelectableWithModal />

export const WithoutBranch = () => (
  <Card className="!gap-4">
    <Text variant="subtext" theme="neutral">
      Installs not on a branch cannot be moved — selection is hidden.
    </Text>
    <SelectableFleetInstalls
      installs={canaryInstalls}
      orgId="org-1"
      appId="app-1"
      currentGroup="canary"
    />
  </Card>
)

export const OpenMoveModal = () => (
  <ModalStory label="Bulk move from canary">
    <StoryBulkMoveModal selected={canaryInstalls.slice(0, 2)} />
  </ModalStory>
)

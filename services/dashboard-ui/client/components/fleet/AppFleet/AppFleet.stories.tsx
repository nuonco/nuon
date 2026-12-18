import { useState, type ReactNode } from 'react'
import { Button } from '@/components/common/Button'
import { Icon } from '@/components/common/Icon'
import { useSurfaces } from '@/hooks/use-surfaces'
import type {
  TAppBranchInstallGroup,
  TAppFleet,
  TAppFleetFilters,
  TAppFleetInstall,
} from '@/types'
import {
  BulkMoveInstallGroupModal,
  type TBulkMoveMode,
} from '../BulkMoveInstallGroup'
import { AppFleet } from './AppFleet'
import {
  appFleet,
  branchesWithoutInstallsFleet,
  emptyAppFleet,
  filteredAppFleet,
} from './AppFleet.fixtures'
import { FleetGroupInstalls } from './FleetGroupInstalls'
import { hasActiveFilters, type TFleetView } from './fleet-utils'

export default {
  title: 'Features / Fleet / App fleet',
}

const storyGroups: TAppBranchInstallGroup[] = [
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
  currentGroup,
  branchName,
}: {
  selected: TAppFleetInstall[]
  currentGroup?: string
  branchName?: string
}) => {
  const [mode, setMode] = useState<TBulkMoveMode>('existing')
  const [targetGroup, setTargetGroup] = useState('')
  const [newGroupName, setNewGroupName] = useState('')

  return (
    <BulkMoveInstallGroupModal
      installs={selected}
      branchName={branchName ?? 'main'}
      currentGroup={currentGroup}
      groups={storyGroups}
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

const FleetStory = ({
  fleet,
  isLoading,
  initialView = 'table',
  initialFilters = {},
  emptyAction,
}: {
  fleet?: TAppFleet
  isLoading?: boolean
  initialView?: TFleetView
  initialFilters?: TAppFleetFilters
  emptyAction?: ReactNode
}) => {
  const { addModal } = useSurfaces()
  const [view, setView] = useState<TFleetView>(initialView)
  const [filters, setFilters] = useState<TAppFleetFilters>(initialFilters)

  const openBulkMove = (
    branchName: string | undefined,
    currentGroup: string | undefined,
    selected: TAppFleetInstall[]
  ) =>
    addModal(
      <StoryBulkMoveModal
        selected={selected}
        currentGroup={currentGroup}
        branchName={branchName}
      />
    )

  return (
    <AppFleet
      fleet={fleet}
      orgId="org-1"
      appId="app-1"
      isLoading={isLoading}
      filters={filters}
      isFiltered={hasActiveFilters(filters)}
      onFiltersChange={(next) =>
        setFilters((current) => ({ ...current, ...next }))
      }
      onClearFilters={() => setFilters({})}
      view={view}
      onViewChange={setView}
      emptyAction={emptyAction}
      labelOptions={['env:prod', 'region:us-east-1', 'tier:canary']}
      componentChoices={[
        { value: 'cmp-api', label: 'api' },
        { value: 'cmp-worker', label: 'worker' },
      ]}
      onBulkMove={(branch, group, selected) =>
        openBulkMove(branch.name, group.name, selected)
      }
      renderGroupInstalls={(branch, group) => (
        <FleetGroupInstalls
          installs={group.installs ?? []}
          orgId="org-1"
          appId="app-1"
          branchId={branch.id}
          branchName={branch.name}
          currentGroup={group.name}
          onLoadMore={group.has_more ? () => undefined : undefined}
          onBulkMove={(selected) =>
            openBulkMove(branch.name, group.name, selected)
          }
        />
      )}
    />
  )
}

export const Table = () => <FleetStory fleet={appFleet} />

export const Board = () => <FleetStory fleet={appFleet} initialView="board" />

export const Filtered = () => (
  <FleetStory
    fleet={filteredAppFleet}
    initialFilters={{ health: 'degraded' }}
  />
)

export const FilteredBoard = () => (
  <FleetStory
    fleet={filteredAppFleet}
    initialView="board"
    initialFilters={{ health: 'degraded' }}
  />
)

export const NoMatches = () => (
  <FleetStory
    fleet={{
      ...appFleet,
      summary: { ...appFleet.summary, matched: 0 },
    }}
    initialFilters={{ rollout: 'behind' }}
  />
)

export const NoAppBranches = () => (
  <FleetStory
    fleet={emptyAppFleet}
    emptyAction={
      <Button>
        <Icon variant="PlusIcon" size={16} />
        Create branch
      </Button>
    }
  />
)

export const BranchesWithoutInstalls = () => (
  <FleetStory fleet={branchesWithoutInstallsFleet} />
)

export const BranchesWithoutInstallsBoard = () => (
  <FleetStory fleet={branchesWithoutInstallsFleet} initialView="board" />
)

export const Loading = () => <FleetStory isLoading />

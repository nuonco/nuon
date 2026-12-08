import { useState } from 'react'
import { Status } from '@/components/common/Status'
import { Text } from '@/components/common/Text'
import { ComponentType } from '@/components/components/ComponentType'
import type { TComponentType } from '@/types'
import {
  DagRows,
  type IDagColumn,
  type IDagRowNode,
  type TDagState,
} from './DagRows'

export interface IConfigComponent {
  id: string
  name: string
  type: TComponentType
  source: string
  needs: string[]
  version: number
  installState?: 'in-sync' | 'drifted' | 'disabled' | 'deploying' | 'failed'
  deployed?: string
}

const INSTALL_STATE: Record<
  NonNullable<IConfigComponent['installState']>,
  { state: TDagState; status: string; text: string }
> = {
  'in-sync': { state: 'done', status: 'active', text: 'In sync' },
  drifted: { state: 'waiting', status: 'drifted', text: 'Drifted' },
  disabled: { state: 'skipped', status: 'noop', text: 'Disabled' },
  deploying: { state: 'running', status: 'deploying', text: 'Deploying' },
  failed: { state: 'failed', status: 'failed', text: 'Failed' },
}

const BUILD_COLUMNS: IDagColumn[] = [
  { id: 'type', header: 'Type', width: '160px' },
  { id: 'source', header: 'Source', width: 'minmax(140px,1fr)' },
  { id: 'needs', header: 'Needs', width: 'minmax(120px,1fr)' },
]

const INSTALL_COLUMNS: IDagColumn[] = [
  { id: 'type', header: 'Type', width: '160px' },
  { id: 'version', header: 'Config', width: '64px' },
  { id: 'deployed', header: 'Last deployed', width: '110px' },
  { id: 'status', header: 'Install state', width: '120px' },
]

export interface IAppConfigRows {
  components: IConfigComponent[]
  mode?: 'config' | 'install'
  initialSelectedId?: string
}

export const AppConfigRows = ({
  components,
  mode = 'config',
  initialSelectedId,
}: IAppConfigRows) => {
  const [selectedId, setSelectedId] = useState(initialSelectedId)

  const nodes: IDagRowNode[] = components.map((component) => {
    const install = component.installState
      ? INSTALL_STATE[component.installState]
      : undefined
    return {
      id: component.id,
      parents: component.needs,
      state: mode === 'install' ? (install?.state ?? 'pending') : 'done',
      label: (
        <Text family="mono" variant="subtext" weight="strong">
          {component.name}
        </Text>
      ),
      cells: {
        type: (
          <ComponentType
            type={component.type}
            displayVariant="name"
            variant="subtext"
          />
        ),
        source: (
          <Text family="mono" variant="subtext" theme="neutral">
            {component.source}
          </Text>
        ),
        needs: (
          <Text variant="subtext" theme="neutral">
            {component.needs.length ? component.needs.join(', ') : 'Nothing'}
          </Text>
        ),
        version: (
          <Text family="mono" variant="subtext" theme="neutral">
            v{component.version}
          </Text>
        ),
        deployed: (
          <Text variant="subtext" theme="neutral">
            {component.deployed ?? 'Never'}
          </Text>
        ),
        status: install ? (
          <Status status={install.status}>{install.text}</Status>
        ) : null,
      },
    }
  })

  return (
    <DagRows
      nodes={nodes}
      columns={mode === 'install' ? INSTALL_COLUMNS : BUILD_COLUMNS}
      selectedId={selectedId}
      onSelect={setSelectedId}
    />
  )
}

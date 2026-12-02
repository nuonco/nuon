import { useState } from 'react'
import { PanelStory } from '@/components/__stories__/helpers'
import { Panel } from '@/components/surfaces/Panel'
import type { TInstallResourceChanges } from '@/types'
import {
  DriftChangesDetails,
  type IDriftChangesDetails,
} from './DriftChangesDetails'

export default { title: 'Features / Installs / Alignment / Change details' }

const data: TInstallResourceChanges = {
  resource_id: 'ic-api',
  inputs_state: 'changed',
  outputs_state: 'changed',
  refreshing: false,
  total: 6,
  changes: [
    {
      kind: 'input',
      name: 'replicas',
      old: '2',
      new: '3',
      old_present: true,
      new_present: true,
      masked: false,
    },
    {
      kind: 'input',
      name: 'extra_config',
      old: 'enabled: true\nreplicas: 2',
      new: '',
      old_present: true,
      new_present: true,
      masked: false,
    },
    {
      kind: 'input',
      name: 'api_key',
      old: 'never display this',
      new: 'or this',
      old_present: true,
      new_present: true,
      masked: true,
    },
    {
      kind: 'output',
      name: 'components.database.outputs.endpoint',
      source_component_id: 'component-database',
      source_deploy_id: 'deploy-database',
      old: 'old.example.com',
      new: 'db.example.com',
      old_present: true,
      new_present: true,
      masked: false,
    },
    {
      kind: 'output',
      name: 'sandbox.outputs.optional',
      old: null,
      new: null,
      old_present: true,
      new_present: false,
      masked: false,
    },
    {
      kind: 'output',
      name: 'install_stack.outputs.config',
      new: { enabled: true, regions: ['us-east-1', 'eu-west-1'] },
      old_present: false,
      new_present: true,
      masked: false,
    },
  ],
}

const Details = (props: Partial<IDriftChangesDetails>) => (
  <DriftChangesDetails
    data={data}
    offset={0}
    limit={20}
    onPageChange={() => {}}
    onRetry={() => {}}
    sourceDeployHref={(change) =>
      change.source_deploy_id
        ? `/org-acme/installs/install-acme/components/${change.source_component_id}/deploys/${change.source_deploy_id}`
        : undefined
    }
    {...props}
  />
)

export const SensitiveAndMissingValues = () => <Details />
export const Loading = () => <Details data={undefined} isLoading />
export const Error = () => (
  <Details
    data={undefined}
    error={{
      status: 503,
      user_error: false,
      error: 'Service unavailable',
      description: 'Try again to load changes.',
    }}
  />
)
export const Refreshing = () => (
  <Details data={{ ...data, refreshing: true }} isFetching />
)
export const RefreshingWithoutEvidence = () => (
  <Details data={{ ...data, refreshing: true, changes: [], total: 0 }} />
)
export const Empty = () => (
  <Details
    data={{
      ...data,
      inputs_state: 'in-sync',
      outputs_state: 'in-sync',
      changes: [],
      total: 0,
    }}
  />
)
export const UnknownHistory = () => (
  <Details
    data={{
      ...data,
      inputs_state: 'unknown',
      outputs_state: 'unknown',
      changes: [],
      total: 0,
    }}
  />
)

export const ManyEntries = () => {
  const [offset, setOffset] = useState(0)
  const changes = Array.from({ length: 65 }, (_, index) => ({
    kind: index < 30 ? 'input' : 'output',
    name: `value_${String(index).padStart(3, '0')}`,
    old: index,
    new: index + 1,
    old_present: true,
    new_present: true,
    masked: false,
  }))
  return (
    <Details
      data={{
        ...data,
        changes: changes.slice(offset, offset + 20),
        total: changes.length,
      }}
      offset={offset}
      onPageChange={setOffset}
    />
  )
}

export const InPanel = () => (
  <PanelStory label="View changes">
    <Panel heading="api · Changes" size="half">
      <Details />
    </Panel>
  </PanelStory>
)

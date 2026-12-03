import { useState } from 'react'
import { PanelStory } from '@/components/__stories__/helpers'
import { Panel } from '@/components/surfaces/Panel'
import type { TInstallResourceDrift } from '@/types'
import {
  DriftChangesDetails,
  type IDriftChangesDetails,
} from './DriftChangesDetails'

export default { title: 'Features / Installs / Alignment / Change details' }

const changes = [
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
]

const byKind = (kind: 'input' | 'output'): TInstallResourceDrift => {
  const entries = changes
    .filter((change) => change.kind === kind)
    .map(({ kind: _, ...change }) => change)
  return {
    resource_id: 'ic-api',
    state: 'changed',
    total: entries.length,
    changes: entries,
  }
}

const Details = ({
  kind = 'output',
  ...props
}: Partial<IDriftChangesDetails>) => (
  <DriftChangesDetails
    kind={kind}
    data={byKind(kind)}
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

export const Inputs = () => <Details kind="input" />
export const Outputs = () => <Details />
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
export const Empty = () => (
  <Details
    data={{ resource_id: 'ic-api', state: 'changed', changes: [], total: 0 }}
  />
)
export const UnknownHistory = () => (
  <Details
    data={{ resource_id: 'ic-api', state: 'unknown', changes: [], total: 0 }}
  />
)

export const ManyEntries = () => {
  const [offset, setOffset] = useState(0)
  const entries = Array.from({ length: 65 }, (_, index) => ({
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
        resource_id: 'ic-api',
        state: 'changed',
        changes: entries.slice(offset, offset + 20),
        total: entries.length,
      }}
      offset={offset}
      onPageChange={setOffset}
    />
  )
}

export const InPanel = () => (
  <PanelStory label="View changes">
    <Panel heading="api · Changes" size="half">
      <div className="flex flex-col gap-6">
        <Details kind="input" />
        <Details />
      </div>
    </Panel>
  </PanelStory>
)

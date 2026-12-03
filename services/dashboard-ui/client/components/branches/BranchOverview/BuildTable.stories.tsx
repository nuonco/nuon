export default {
  title: 'Features / Branches / Build table mockup',
}

import type { ColumnDef } from '@tanstack/react-table'
import { Button } from '@/components/common/Button'
import { Status } from '@/components/common/Status'
import { Table } from '@/components/common/Table'
import { Text } from '@/components/common/Text'
import { BuildRow } from '@/components/branches/WorkflowStepDetail/steps/BuildStep'
import type { TChangedBuildRow } from './changed-builds'
import { orderBuildRows } from './partition-build-rows'

const cause = (row: TChangedBuildRow) => {
  if (row.kind === 'stack') {
    if (row.skipReason) return 'Not shareable'
    if (row.changeReason === 'no_changes') return 'Reused'
    return ''
  }
  if (row.changeReason === 'config_changed') return 'Config'
  if (row.changeReason === 'source_changed') return 'Source'
  if (row.changeReason === 'source_and_config') return 'Source and config'
  return ''
}

const columns: ColumnDef<TChangedBuildRow>[] = [
  { accessorKey: 'name', header: 'Name' },
  {
    id: 'cause',
    header: 'Cause',
    cell: (i) => (
      <Text variant="body" title={i.row.original.skipReason}>
        {cause(i.row.original)}
      </Text>
    ),
  },
  {
    accessorKey: 'status',
    header: 'Status',
    cell: (i) => <Status status={i.getValue() as string} />,
  },
  {
    id: 'action',
    header: '',
    meta: { className: 'text-right' },
    cell: (i) =>
      i.row.original.kind === 'stack' ? (
        i.row.original.href ? (
          <Button size="sm" variant="secondary" href={i.row.original.href}>
            Download template
          </Button>
        ) : null
      ) : (
        <Button size="sm" variant="secondary">
          View build
        </Button>
      ),
  },
]

const BuildTable = ({ rows }: { rows: TChangedBuildRow[] }) => (
  <Table<TChangedBuildRow>
    columns={columns}
    data={orderBuildRows(rows)}
    enableSearch={false}
    enableSorting={false}
  />
)

const OverviewSections = BuildTable

const api: TChangedBuildRow = {
  id: 'api',
  name: 'api',
  status: 'success',
  changeReason: 'source_changed',
  kind: 'component',
}
const cache: TChangedBuildRow = {
  id: 'cache',
  name: 'cache',
  status: 'success',
  changeReason: 'config_changed',
  kind: 'component',
}
const sandbox: TChangedBuildRow = {
  id: 'sandbox',
  name: 'Sandbox',
  status: 'success',
  changeReason: 'source_changed',
  kind: 'sandbox',
}
const stack = (o: Partial<TChangedBuildRow> = {}): TChangedBuildRow => ({
  id: 'stack',
  name: 'Stack template',
  status: 'success',
  kind: 'stack',
  href: 'https://cdn.example.com/acme-app/stack-template.json',
  ...o,
})

export const OverviewBuilt = () => (
  <OverviewSections rows={[api, sandbox, stack(), cache]} />
)
export const OverviewReused = () => (
  <OverviewSections
    rows={[
      api,
      sandbox,
      stack({ status: 'skipped', changeReason: 'no_changes' }),
      cache,
    ]}
  />
)
export const OverviewNotShareable = () => (
  <OverviewSections
    rows={[
      api,
      sandbox,
      stack({
        status: 'skipped',
        href: undefined,
        skipReason:
          'The runner nested template declares a RunnerApiToken parameter.',
      }),
      cache,
    ]}
  />
)
export const OverviewStackFailed = () => (
  <OverviewSections
    rows={[api, sandbox, stack({ status: 'error', href: undefined }), cache]}
  />
)
export const OverviewStackInProgress = () => (
  <OverviewSections
    rows={[
      api,
      sandbox,
      stack({ status: 'in-progress', href: undefined }),
      cache,
    ]}
  />
)
export const OverviewNoSandbox = () => (
  <OverviewSections rows={[api, stack(), cache]} />
)
export const OverviewStackOnly = () => <OverviewSections rows={[stack()]} />

// Pull request preview: same sections, rows stay BuildRow expanders.
const previewRows = [
  {
    component_id: 'cmp-api',
    component_name: 'api',
    component_type: 'external_image',
    status: 'success',
    change_reason: 'source_changed',
  },
  {
    component_id: 'cmp-worker',
    component_name: 'worker',
    component_type: 'helm_chart',
    status: 'building',
    change_reason: 'config_changed',
  },
  {
    component_id: 'sandbox',
    component_type: 'sandbox',
    component_name: 'Sandbox',
    status: 'success',
    change_reason: 'source_changed',
  },
  {
    component_id: 'stack',
    component_type: 'stack',
    component_name: 'Stack template',
    status: 'success',
    change_reason: 'source_changed',
    platform: 'aws',
    download_url: 'https://cdn.example.com/acme-app/stack-template.json',
  },
]

const PreviewSections = ({ rows }: { rows: any[] }) => (
  <div className="w-full max-w-2xl overflow-hidden rounded-[10px] border text-left divide-y">
    {orderBuildRows(rows).map((b, i) => (
      <BuildRow
        key={b.component_id ?? i}
        rowId={String(b.component_id ?? i)}
        build={b}
        type={
          b.component_type === 'sandbox' || b.component_type === 'stack'
            ? undefined
            : b.component_type
        }
      />
    ))}
  </div>
)

export const PreviewBuilding = () => <PreviewSections rows={previewRows} />
export const PreviewStackNotShareable = () => (
  <PreviewSections
    rows={previewRows.map((r) =>
      r.component_type === 'stack'
        ? {
            ...r,
            status: 'skipped',
            download_url: undefined,
            skip_reason:
              'The runner nested template declares a RunnerApiToken parameter.',
          }
        : r
    )}
  />
)
export const PreviewNoSandbox = () => (
  <PreviewSections
    rows={previewRows.filter((r) => r.component_type !== 'sandbox')}
  />
)

import type { ColumnDef } from '@tanstack/react-table'
import { Button } from '@/components/common/Button'
import { Link } from '@/components/common/Link'
import { Status } from '@/components/common/Status'
import { Table } from '@/components/common/Table'
import { Text } from '@/components/common/Text'
import type { TChangedBuildRow } from './changed-builds'
import { orderBuildRows } from './partition-build-rows'

const buildCauseLabel = (row: TChangedBuildRow) => {
  if (row.kind === 'stack') {
    if (row.skipReason) return 'Not shareable'
    if (row.changeReason === 'no_changes') return 'Reused'
    return ''
  }
  const reason = row.changeReason
  if (reason === 'config_changed') return 'Config'
  if (reason === 'source_changed') return 'Source'
  if (reason === 'source_and_config') return 'Source and config'
  return ''
}

const buildColumns = (
  onSelectBuild?: (build: TChangedBuildRow) => void
): ColumnDef<TChangedBuildRow>[] => [
  {
    accessorKey: 'name',
    header: 'Name',
    cell: (info) =>
      info.row.original.href && info.row.original.kind !== 'stack' ? (
        <Link href={info.row.original.href} variant="inline">
          {info.getValue() as string}
        </Link>
      ) : (
        <Text variant="body">{info.getValue() as string}</Text>
      ),
  },
  {
    id: 'cause',
    header: 'Cause',
    cell: (info) => (
      <Text variant="body" title={info.row.original.skipReason}>
        {buildCauseLabel(info.row.original)}
      </Text>
    ),
  },
  {
    accessorKey: 'status',
    header: 'Status',
    cell: (info) => <Status status={info.getValue() as string} />,
  },
  {
    id: 'details',
    header: '',
    enableSorting: false,
    meta: { className: 'text-right' },
    cell: (info) => {
      const row = info.row.original
      if (row.kind === 'stack') {
        return row.href ? (
          <Button href={row.href} size="sm" variant="secondary">
            Download template
          </Button>
        ) : null
      }
      if (onSelectBuild && row.componentId) {
        return (
          <Button
            size="sm"
            variant="secondary"
            onClick={() => onSelectBuild(row)}
          >
            View build
          </Button>
        )
      }
      return row.href ? (
        <Button href={row.href} size="sm" variant="secondary">
          View build
        </Button>
      ) : null
    },
  },
]

export const BuildTable = ({
  rows,
  onSelectBuild,
  isLoading,
  emptyMessage = 'No builds for this run.',
}: {
  rows: TChangedBuildRow[]
  onSelectBuild?: (build: TChangedBuildRow) => void
  isLoading?: boolean
  emptyMessage?: string
}) => (
  <Table<TChangedBuildRow>
    columns={buildColumns(onSelectBuild)}
    data={orderBuildRows(rows)}
    isLoading={isLoading && rows.length === 0}
    enableSearch={false}
    enableSorting={false}
    skeletonRows={3}
    emptyStateProps={{ emptyMessage }}
  />
)

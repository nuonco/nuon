import { useMemo } from 'react'
import type { ColumnDef } from '@tanstack/react-table'
import { Status } from '@/components/common/Status'
import { Table } from '@/components/common/Table'
import { Text } from '@/components/common/Text'
import { Time } from '@/components/common/Time'
import { BranchConfigDetailsButton } from '@/components/branches/BranchConfigDetails'
import type { TAppConfig } from '@/types'

export interface IBranchConfigsTable {
  configs: TAppConfig[]
  isLoading?: boolean
  appId?: string
}

export const BranchConfigsTable = ({
  configs,
  isLoading,
  appId,
}: IBranchConfigsTable) => {
  const columns = useMemo<ColumnDef<TAppConfig, unknown>[]>(
    () => [
      {
        id: 'commit',
        accessorFn: (config) =>
          config?.vcs_connection_commit?.message?.split('\n')[0]?.trim() ?? '',
        header: 'Run',
        cell: ({ row }) => {
          const commit = row.original?.vcs_connection_commit
          const subject = commit?.message?.split('\n')[0]?.trim()
          const label =
            subject ||
            (commit?.sha ? commit.sha.slice(0, 7) : undefined) ||
            'View details'
          return (
            <BranchConfigDetailsButton config={row.original} appId={appId}>
              {label}
            </BranchConfigDetailsButton>
          )
        },
      },
      {
        id: 'status',
        accessorFn: (config) =>
          config?.status_v2?.status || config?.status || '',
        header: 'Status',
        enableSorting: false,
        cell: ({ row }) => (
          <Status
            variant="badge"
            status={
              row.original?.status_v2?.status ||
              row.original?.status ||
              'unknown'
            }
          />
        ),
      },
      {
        id: 'source',
        accessorFn: (config) =>
          config?.vcs_connection_commit?.author_name ||
          config?.cli_version ||
          '',
        header: 'Source',
        cell: ({ row }) => {
          const commit = row.original?.vcs_connection_commit

          if (commit) {
            return (
              <Text variant="subtext" theme="neutral">
                {commit.author_name || 'git'}
              </Text>
            )
          }

          return (
            <Text variant="subtext" theme="neutral">
              {row.original?.cli_version
                ? `CLI ${row.original.cli_version}`
                : 'Unknown'}
            </Text>
          )
        },
      },
      {
        accessorKey: 'created_at',
        header: 'Created',
        cell: ({ row }) => (
          <Time
            variant="subtext"
            time={row.original?.created_at}
            format="relative"
          />
        ),
      },
    ],
    [appId]
  )

  return (
    <Table<TAppConfig>
      tableId="branch-configs"
      columns={columns}
      data={configs ?? []}
      enableSearch={false}
      isLoading={isLoading}
      initialSorting={[{ id: 'created_at', desc: true }]}
      emptyStateProps={{
        variant: 'table',
        emptyTitle: 'No runs yet',
        emptyMessage:
          'Branch runs appear here once this branch completes a run.',
      }}
    />
  )
}

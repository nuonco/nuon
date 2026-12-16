import { useMemo } from 'react'
import { useSearchParams } from 'react-router'
import type { ColumnDef } from '@tanstack/react-table'
import { Button } from '@/components/common/Button'
import { CloudPlatform } from '@/components/common/CloudPlatform'
import { Link } from '@/components/common/Link'
import { RadioFilterDropdown } from '@/components/common/RadioFilterDropdown'
import { Table } from '@/components/common/Table'
import { Text } from '@/components/common/Text'
import { Time } from '@/components/common/Time'
import { FormErrorBanner } from '@/components/common/form/FormErrorBanner'
import { ListPage } from '@/components/layout/ListPage'
import type { TAPIError, TCloudConnectionSummary } from '@/types'
import type { TPaginationMeta } from '@/lib/api'
import { ConnectionStatus } from '../ConnectionStatus'
import { isImagePreset } from '../repository-scope'

export const ConnectionsList = ({
  connections,
  orgId,
  isLoading = false,
  error,
  pagination,
}: {
  connections: TCloudConnectionSummary[]
  orgId: string
  isLoading?: boolean
  error?: TAPIError | null
  pagination?: TPaginationMeta & { offset?: number }
}) => {
  const createHref = `/${orgId}/settings/cloud-connections/create`
  const [params, setParams] = useSearchParams()
  const search = params.get('q') || ''
  const platform = params.get('platform') || undefined
  const preset = params.get('preset') || undefined
  const isFiltered = !!(search || platform || preset)
  const setFilter = (key: string, value?: string) => {
    setParams((previous) => {
      const next = new URLSearchParams(previous)
      if (value) next.set(key, value)
      else next.delete(key)
      next.delete('offset')
      return next
    })
  }
  const columns = useMemo<ColumnDef<TCloudConnectionSummary>[]>(
    () => [
      {
        accessorKey: 'name',
        header: 'Name',
        cell: ({ row }) => (
          <Link
            href={`/${orgId}/settings/cloud-connections/${row.original.id}`}
          >
            <Text family="mono" weight="strong" className="break-all">
              {row.original.name}
            </Text>
          </Link>
        ),
      },
      {
        accessorKey: 'platform',
        header: 'Cloud',
        cell: ({ row }) => (
          <CloudPlatform
            platform={row.original.platform}
            displayVariant={row.original.platform === 'gcp' ? 'name' : 'abbr'}
            colorVariant="color"
            variant="subtext"
          />
        ),
      },
      {
        accessorKey: 'target_id',
        header: 'Cloud target',
        cell: ({ row }) => (
          <div className="flex flex-col gap-1">
            <Text family="mono" variant="subtext">
              {row.original.target_id}
            </Text>
            {row.original.default_region ? (
              <Text theme="neutral" family="mono" variant="subtext">
                {row.original.default_region}
              </Text>
            ) : null}
          </div>
        ),
      },
      {
        accessorKey: 'preset',
        header: 'Access',
        cell: ({ row }) => {
          const connection = row.original
          return (
            <div className="flex flex-col gap-1">
              <Text variant="subtext">
                {isImagePreset(connection.preset)
                  ? 'Image repositories'
                  : connection.preset === 'stacks'
                    ? 'Install stacks'
                    : connection.preset === 'aws-marketplace-seller'
                      ? 'AWS Marketplace seller'
                      : 'Custom'}
              </Text>
              {isImagePreset(connection.preset) && (
                <Text variant="subtext" theme="neutral">
                  {connection.preset === 'acr'
                    ? 'Azure Container Registry'
                    : connection.preset === 'gar'
                      ? 'Google Artifact Registry'
                      : 'Amazon ECR'}
                </Text>
              )}
            </div>
          )
        },
      },
      {
        accessorKey: 'status',
        header: 'Status',
        cell: ({ row }) => <ConnectionStatus connection={row.original} />,
      },
      {
        accessorKey: 'principal',
        header: 'Principal',
        enableSorting: false,
        meta: { defaultHidden: true },
        cell: ({ row }) => (
          <Text family="mono" variant="subtext" className="break-all">
            {row.original.principal || '—'}
          </Text>
        ),
      },
      {
        id: 'used_by',
        accessorFn: (connection) => connection.used_by?.installs ?? 0,
        header: 'Used by',
        meta: { defaultHidden: true },
        cell: ({ row }) => {
          const installs = row.original.used_by?.installs ?? 0
          const repositories = row.original.used_by?.image_repositories ?? 0
          return (
            <div className="flex flex-col gap-1">
              <Text variant="subtext">
                {installs} install{installs === 1 ? '' : 's'}
              </Text>
              {repositories ? (
                <Text variant="subtext" theme="neutral">
                  {repositories} image repositor
                  {repositories === 1 ? 'y' : 'ies'}
                </Text>
              ) : null}
            </div>
          )
        },
      },
      {
        accessorKey: 'last_verified_at',
        header: 'Last verified',
        meta: { defaultHidden: true },
        cell: ({ row }) =>
          row.original.last_verified_at ? (
            <Time
              time={row.original.last_verified_at}
              format="relative"
              variant="subtext"
            />
          ) : (
            <Text variant="subtext" theme="neutral">
              Never
            </Text>
          ),
      },
      {
        accessorKey: 'created_at',
        header: 'Created',
        meta: { defaultHidden: true },
        cell: ({ row }) => (
          <Time
            time={row.original.created_at}
            format="relative"
            variant="subtext"
          />
        ),
      },
    ],
    [orgId]
  )
  return (
    <ListPage
      title="Cloud connections"
      description="Manage cloud identities Nuon can use for install stacks and image repository access in this org."
      createAction={
        <Button variant="primary" href={createHref}>
          Create cloud connection
        </Button>
      }
    >
      <FormErrorBanner
        error={error}
        fallback="Cloud connections failed to load"
      />
      <Table
        tableId="cloud-connections"
        columns={columns}
        data={connections}
        isLoading={isLoading}
        pagination={pagination}
        enableSearch={connections.length > 0 || isLoading || isFiltered}
        searchPlaceholder="Search connections..."
        filterActions={
          <>
            <RadioFilterDropdown
              id="cloud-connections-filter-cloud"
              label="Cloud"
              options={[
                { value: 'aws', label: 'AWS' },
                { value: 'gcp', label: 'Google Cloud' },
                { value: 'azure', label: 'Azure' },
              ]}
              selected={platform}
              onChange={(value) => setFilter('platform', value)}
            />
            <RadioFilterDropdown
              id="cloud-connections-filter-access"
              label="Access"
              options={[
                { value: 'stacks', label: 'Install stacks' },
                { value: 'ecr,gar,acr', label: 'Image repositories' },
                { value: 'custom', label: 'Custom' },
              ]}
              selected={preset}
              onChange={(value) => setFilter('preset', value)}
            />
          </>
        }
        emptyStateProps={
          isFiltered
            ? {
                emptyTitle: 'No cloud connections found',
                emptyMessage:
                  'Change the cloud or access filters, or try another search.',
              }
            : {
                emptyTitle: 'No cloud connections yet',
                emptyMessage:
                  'A cloud connection gives Nuon access to cloud resources through a principal you control. Create a connection for install stacks or private image repositories.',
                action: (
                  <Button variant="secondary" href={createHref}>
                    Create cloud connection
                  </Button>
                ),
              }
        }
      />
    </ListPage>
  )
}

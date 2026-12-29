import type { ColumnDef } from '@tanstack/react-table'
import { Badge } from '@/components/common/Badge'
import { ID } from '@/components/common/ID'
import { Link } from '@/components/common/Link'
import { Table } from '@/components/common/Table'
import { Text } from '@/components/common/Text'
import { Time } from '@/components/common/Time'
import type { TAppPolicyConfig } from '@/types'

type TPolicyRow = {
  id: string
  name: string
  nameHref: string
  type: string
  engine: string
  components: string[]
  contents: string
  createdAt: string
}

function extractPolicyName(contents: string, engine: string): string {
  if (!contents) return 'Unnamed Policy'

  if (engine === 'kyverno') {
    const match = contents.match(
      /metadata:\s*\n\s*name:\s*["']?([^"'\n]+)["']?/
    )
    if (match) return match[1].trim()
  }

  if (engine === 'opa') {
    const match = contents.match(/package\s+([^\s]+)/)
    if (match) return match[1].trim()
  }

  return 'Unnamed Policy'
}

function formatPolicyType(type: string): string {
  return type
    .split('_')
    .map((word) => word.charAt(0).toUpperCase() + word.slice(1))
    .join(' ')
}

function parsePolicyToTableData(
  policies: TAppPolicyConfig[],
  orgId: string,
  appId: string,
  branchId?: string
): TPolicyRow[] {
  const basePath = branchId
    ? `/${orgId}/apps/${appId}/branches/${branchId}`
    : `/${orgId}/apps/${appId}`
  return policies.map((policy) => ({
    id: policy.id || '',
    name:
      policy.name ||
      extractPolicyName(policy.contents || '', policy.engine || ''),
    nameHref: `${basePath}/policies/${policy.id}`,
    type: policy.type || '',
    engine: policy.engine || '',
    components: policy.components || [],
    contents: policy.contents || '',
    createdAt: policy.created_at || '',
  }))
}

export const policiesTableColumns: ColumnDef<TPolicyRow>[] = [
  {
    accessorKey: 'name',
    header: 'Policy Name',
    cell: (info) => (
      <span>
        <Text variant="body">
          <Link href={info.row.original.nameHref} variant="inline">
            {info.getValue() as string}
          </Link>
        </Text>
        <ID>{info.row.original.id}</ID>
      </span>
    ),
    enableSorting: true,
  },
  {
    accessorKey: 'type',
    header: 'Type',
    cell: (info) => (
      <Text variant="subtext">
        {formatPolicyType(info.getValue() as string)}
      </Text>
    ),
  },
  {
    accessorKey: 'engine',
    header: 'Engine',
    cell: (info) => (
      <Badge variant="code" theme="neutral">
        {info.getValue() as string}
      </Badge>
    ),
  },
  {
    accessorKey: 'components',
    header: 'Components',
    cell: (info) => {
      const components = info.getValue() as string[]
      const isSandbox = info.row.original.type === 'sandbox'
      if (isSandbox) {
        return <Text variant="subtext">Sandbox</Text>
      }
      if (components?.includes('*')) {
        return <Text variant="subtext">All components</Text>
      }
      if (!components || components.length === 0) {
        return <Text variant="subtext">No components</Text>
      }
      return (
        <div className="flex flex-wrap gap-1">
          {components.slice(0, 3).map((comp) => (
            <Badge key={comp} theme="neutral">
              {comp}
            </Badge>
          ))}
          {components.length > 3 && (
            <Text variant="subtext">+{components.length - 3} more</Text>
          )}
        </div>
      )
    },
  },
  {
    accessorKey: 'createdAt',
    header: 'Created',
    meta: { defaultHidden: true },
    cell: (info) =>
      info.getValue() ? (
        <Time
          variant="subtext"
          time={info.getValue() as string}
          format="relative"
        />
      ) : (
        <Text variant="subtext" theme="neutral">
          —
        </Text>
      ),
  },
  {
    accessorKey: 'id',
    id: 'actions',
    header: '',
    enableSorting: false,
    cell: () => null,
  },
]

export const PoliciesTable = ({
  policies,
  orgId,
  appId,
  branchId,
  isLoading,
}: {
  policies: TAppPolicyConfig[]
  orgId: string
  appId: string
  branchId?: string
  isLoading?: boolean
}) => {
  const data = parsePolicyToTableData(policies, orgId, appId, branchId)
  const basePath = branchId
    ? `/${orgId}/apps/${appId}/branches/${branchId}`
    : `/${orgId}/apps/${appId}`

  const columns: ColumnDef<TPolicyRow>[] = policiesTableColumns.map((col) => {
    if (col.id === 'actions') {
      return {
        ...col,
        cell: (info) => (
          <Text>
            <Link
              href={`${basePath}/policies/${info.row.original.id}`}
              variant="inline"
            >
              View policy
            </Link>
          </Text>
        ),
      }
    }
    return col
  })

  return (
    <Table<TPolicyRow>
      tableId="policies"
      columns={columns}
      data={data}
      isLoading={isLoading}
      enableSearch={false}
      emptyStateProps={{
        emptyMessage: 'No policies configured for this app.',
        emptyTitle: 'No policies',
      }}
      pagination={{
        limit: data.length || 10,
        offset: 0,
        hasNext: false,
      }}
    />
  )
}

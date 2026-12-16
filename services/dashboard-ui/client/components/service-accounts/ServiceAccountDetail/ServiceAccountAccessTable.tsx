import { useMemo } from 'react'
import type { ColumnDef } from '@tanstack/react-table'
import { Badge } from '@/components/common/Badge'
import { ClickToCopy } from '@/components/common/ClickToCopy'
import { Table } from '@/components/common/Table'
import { Text } from '@/components/common/Text'
import { Time } from '@/components/common/Time'
import { Tooltip } from '@/components/common/Tooltip'
import { FormErrorBanner } from '@/components/common/form/FormErrorBanner'
import type { TAccessBinding, TAccountAccess, TAPIError } from '@/types'
import {
  invalidAccess,
  isAccessValid,
  scopeSummary,
} from '@/utils/access-draft'
import { humanize } from '@/utils/string-utils'

type TAccessRow = TAccessBinding & { protected: boolean }

export const accessRows = (access?: TAccountAccess): TAccessRow[] => [
  ...(access?.bindings ?? []).map((b) => ({ ...b, protected: false })),
  ...(access?.protected_bindings ?? []).map((b) => ({ ...b, protected: true })),
]

const RoleCell = ({ row }: { row: TAccessRow }) => (
  <div className="flex flex-wrap items-center gap-2">
    <Text variant="body" weight="strong">
      {row.role?.title || humanize(row.role?.system_key) || 'Unknown role'}
    </Text>
    {row.protected ? (
      <Badge size="sm" theme="default">
        System · Not editable
      </Badge>
    ) : null}
  </div>
)

const ScopeCell = ({ row }: { row: TAccessRow }) => {
  const { label, id } = scopeSummary({
    kind: row.scope_kind ?? '',
    id: row.scope_id ?? '',
    label: row.scope_label,
  })
  return (
    <div className="flex min-w-0 flex-col gap-1">
      <div className="flex flex-wrap items-center gap-2">
        <Text variant="body">{label}</Text>
        {isAccessValid(row) ? null : (
          <Tooltip
            tipContent={`Grants no access. ${invalidAccess(row).reason}`}
          >
            <Badge size="sm" theme="warn">
              {invalidAccess(row).label}
            </Badge>
          </Tooltip>
        )}
      </div>
      {id ? (
        <Text
          family="mono"
          variant="subtext"
          theme="neutral"
          className="break-all"
        >
          <ClickToCopy>{id}</ClickToCopy>
        </Text>
      ) : null}
    </div>
  )
}

export const ServiceAccountAccessTable = ({
  access,
  isLoading,
  error,
}: {
  access?: TAccountAccess
  isLoading: boolean
  error?: TAPIError | null
}) => {
  const columns: ColumnDef<TAccessRow>[] = useMemo(
    () => [
      {
        id: 'role',
        header: 'Role',
        cell: (props) => <RoleCell row={props.row.original} />,
      },
      {
        id: 'scope',
        header: 'Applies to',
        cell: (props) => <ScopeCell row={props.row.original} />,
      },
      {
        header: 'Granted',
        accessorKey: 'created_at',
        cell: (props) => {
          const value = props.getValue<string>()
          return value ? <Time time={value} format="relative" /> : '—'
        },
      },
    ],
    []
  )
  const rows = useMemo(() => accessRows(access), [access])

  if (error && !access) {
    return <FormErrorBanner error={error} fallback="Unable to load access" />
  }

  return (
    <Table<TAccessRow>
      tableId="service-account-access"
      columns={columns}
      data={rows}
      isLoading={isLoading}
      enableSearch={false}
      enableSorting={false}
      skeletonRows={2}
      emptyStateProps={{
        emptyTitle: 'No roles yet',
        emptyMessage:
          'This account can’t do anything until it has a role. Edit access to grant one.',
      }}
    />
  )
}

import { useMemo } from 'react'
import type { ColumnDef } from '@tanstack/react-table'
import { Badge } from '@/components/common/Badge'
import { ID } from '@/components/common/ID'
import { type IPagination } from '@/components/common/Pagination'
import { Status } from '@/components/common/Status'
import { Table } from '@/components/common/Table'
import { Text } from '@/components/common/Text'
import { Time } from '@/components/common/Time'
import { Panel } from '@/components/surfaces/Panel'
import { usePanelDeepLinks } from '@/hooks/use-panel-deep-links'
import { InstallRoleDetail } from '../InstallRoleDetail'
import type { TInstallRole } from '@/lib/ctl-api/installs/get-latest-install-roles'
import type { TNamedIAMPolicy } from '@/lib/ctl-api/installs/get-install-app-permissions-config'
import { humanize } from '@/utils/string-utils'

const panelLinkClass =
  '!p-0 !h-auto !border-none !rounded-none !bg-transparent hover:!bg-transparent active:!bg-transparent focus:!shadow-none text-primary-600 dark:text-primary-500 hover:text-primary-800 hover:dark:text-primary-400 active:text-primary-900 active:dark:text-primary-600'

function RolePanelHeading({ role }: { role: TInstallRole }) {
  return (
    <div className="flex flex-col">
      <Text variant="h3">{role.app_role_config?.display_name}</Text>
      <Text variant="subtext" theme="neutral" weight="normal">
        {role.app_role_config?.description}
      </Text>
    </div>
  )
}

const NO_NAMED_POLICIES: TNamedIAMPolicy[] = []

export const InstallRolesTable = ({
  roles,
  namedPolicies = NO_NAMED_POLICIES,
  isLoading,
  pagination,
}: {
  roles: TInstallRole[]
  namedPolicies?: TNamedIAMPolicy[]
  isLoading?: boolean
  pagination?: Omit<IPagination, 'position'>
}) => {
  usePanelDeepLinks((key) => {
    const role = roles.find(
      (item) =>
        key === item.id ||
        key === `${item.id}-name` ||
        key === `${item.id}-action`
    )
    if (!role) return null
    return (
      <Panel
        heading={<RolePanelHeading role={role} />}
        panelKey={key}
        size="3/4"
      >
        <InstallRoleDetail installRole={role} namedPolicies={namedPolicies} />
      </Panel>
    )
  })
  const columns = useMemo<ColumnDef<TInstallRole, unknown>[]>(
    () => [
      {
        accessorKey: 'app_role_config.display_name',
        header: 'Name',
        cell: ({ row }) => (
          <Panel
            size="3/4"
            panelKey={`${row.original.id}-name`}
            heading={<RolePanelHeading role={row.original} />}
            triggerButton={{
              variant: 'ghost',
              className: panelLinkClass,
              children: (
                <span className="flex flex-col items-start">
                  {row.original.app_role_config?.display_name}
                  <ID>{row.original.id}</ID>
                </span>
              ),
            }}
          >
            <InstallRoleDetail
              installRole={row.original}
              namedPolicies={namedPolicies}
            />
          </Panel>
        ),
      },
      {
        accessorKey: 'app_role_config.type',
        header: 'Type',
        cell: ({ row }) => (
          <Badge theme="neutral">
            {humanize(row.original.app_role_config?.type)}
          </Badge>
        ),
      },
      {
        id: 'named_policies',
        header: 'Named policies',
        cell: ({ row }) => (
          <Text variant="subtext">
            {row.original.app_role_config?.named_policy_names?.length ?? 0}
          </Text>
        ),
      },
      {
        accessorKey: 'provisioned',
        header: 'Status',
        cell: ({ row }) => (
          <Status status={row.original.provisioned ? 'active' : 'inactive'}>
            {row.original.provisioned ? 'Provisioned' : 'Not provisioned'}
          </Status>
        ),
      },
      {
        accessorKey: 'enabled',
        header: 'Enabled',
        meta: { defaultHidden: true },
        cell: ({ row }) => (
          <Status status={row.original.enabled ? 'active' : 'disabled'}>
            {row.original.enabled ? 'Enabled' : 'Disabled'}
          </Status>
        ),
      },
      {
        accessorKey: 'created_at',
        header: 'Created',
        meta: { defaultHidden: true },
        cell: ({ row }) => (
          <Time
            variant="subtext"
            time={row.original.created_at}
            format="relative"
          />
        ),
      },
      {
        accessorKey: 'last_used_at',
        header: 'Last used',
        cell: ({ row }) =>
          row.original.last_used_at ? (
            <Time
              variant="subtext"
              time={row.original.last_used_at}
              format="relative"
            />
          ) : (
            <Text variant="subtext" theme="neutral">
              Never
            </Text>
          ),
      },
      {
        id: 'actions',
        header: '',
        enableSorting: false,
        cell: ({ row }) => (
          <Panel
            size="3/4"
            panelKey={`${row.original.id}-action`}
            heading={<RolePanelHeading role={row.original} />}
            triggerButton={{
              variant: 'ghost',
              className: panelLinkClass,
              children: (
                <span className="flex items-center gap-1.5">View role</span>
              ),
            }}
          >
            <InstallRoleDetail
              installRole={row.original}
              namedPolicies={namedPolicies}
            />
          </Panel>
        ),
      },
    ],
    [namedPolicies]
  )

  return (
    <Table
      tableId="install-roles"
      columns={columns}
      data={roles}
      isLoading={isLoading}
      pagination={pagination}
      searchPlaceholder="Search by name or ID..."
      emptyMessage="No roles found"
    />
  )
}

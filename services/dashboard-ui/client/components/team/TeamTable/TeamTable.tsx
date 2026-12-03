import { useMemo } from 'react'
import type { ColumnDef } from '@tanstack/react-table'
import { Dropdown } from '@/components/common/Dropdown'
import { Icon } from '@/components/common/Icon'
import { Menu } from '@/components/common/Menu'
import { Status } from '@/components/common/Status'
import { Table } from '@/components/common/Table'
import { Text } from '@/components/common/Text'
import { Time } from '@/components/common/Time'
import type { TAccount } from '@/types'
import { RemoveUserButton } from '@/components/team/RemoveUser'
import { ChangeRoleButton } from '@/components/team/ChangeRole'
import { RoleAssignments } from '@/components/team/RoleAssignments'
import { roleAssignments, type TRoleAssignment } from '@/utils/role-bindings'

export type TTeamMemberRow = {
  id: string
  name: string
  email: string
  roles: TRoleAssignment[]
  status: string
  accountCreatedAt?: string
  account: TAccount
}

export function parseAccountToTableData(
  members: TAccount[],
  roleTitles: (roleType: string | undefined) => string
): TTeamMemberRow[] {
  return members.map((member) => {
    return {
      id: member.id || '',
      name: member.email?.split('@')[0] || 'Unknown',
      email: member.email || '',
      roles: roleAssignments(member, roleTitles),
      status: 'active',
      accountCreatedAt: member.created_at,
      account: member,
    }
  })
}

const ActionCell = ({
  account,
  isSelf,
}: {
  account: TAccount
  isSelf: boolean
}) => (
  <Dropdown
    id={`action-${account.id}`}
    buttonText={<Icon variant="DotsThreeIcon" size={20} weight="bold" />}
    hideIcon
    variant="ghost"
    buttonClassName="!p-1"
    alignment="right"
  >
    <Menu>
      {!isSelf ? (
        <span>
          <ChangeRoleButton account={account} isMenuButton />
        </span>
      ) : null}
      <span>
        <RemoveUserButton account={account} isMenuButton />
      </span>
    </Menu>
  </Dropdown>
)

export const TEAM_TABLE_LIMIT = 20

export const TeamTable = ({
  data,
  roleTitles,
  isLoading,
  pagination,
  currentAccountId,
}: {
  data: TAccount[]
  roleTitles: (roleType: string | undefined) => string
  isLoading: boolean
  pagination: { hasNext: boolean; offset: number; limit: number }
  currentAccountId?: string
}) => {
  const columns: ColumnDef<TTeamMemberRow>[] = useMemo(
    () => [
      {
        header: 'Name',
        accessorKey: 'name',
        cell: (props) => (
          <Text variant="body" weight="strong">
            {props.getValue<string>()}
          </Text>
        ),
      },
      {
        header: 'Email',
        accessorKey: 'email',
        cell: (props) => (
          <Text
            variant="body"
            className="text-primary-600 dark:text-primary-400"
          >
            {props.getValue<string>()}
          </Text>
        ),
      },
      {
        header: 'Role assignments',
        accessorKey: 'roles',
        enableSorting: false,
        cell: (props) => (
          <RoleAssignments assignments={props.row.original.roles} />
        ),
      },
      {
        header: 'Status',
        accessorKey: 'status',
        cell: (props) => (
          <Status status={props.getValue<string>()} variant="badge">
            Joined
          </Status>
        ),
      },
      {
        header: 'Account created',
        accessorKey: 'accountCreatedAt',
        meta: { defaultHidden: true },
        cell: (props) =>
          props.getValue<string>() ? (
            <Time time={props.getValue<string>()} format="relative" />
          ) : (
            <Text theme="neutral">—</Text>
          ),
      },
      {
        id: 'action',
        header: 'Action',
        cell: (props) => (
          <ActionCell
            account={props.row.original.account}
            isSelf={props.row.original.account.id === currentAccountId}
          />
        ),
      },
    ],
    [currentAccountId]
  )

  return (
    <Table<TTeamMemberRow>
      tableId="team"
      columns={columns}
      data={parseAccountToTableData(data, roleTitles)}
      isLoading={isLoading}
      pagination={pagination}
      enableSearch={false}
      emptyStateProps={{
        emptyTitle: 'No team members',
        emptyMessage: 'No team members found.',
      }}
    />
  )
}

import { useMemo } from 'react'
import type { ColumnDef } from '@tanstack/react-table'
import { Banner } from '@/components/common/Banner'
import { Button } from '@/components/common/Button'
import { Dropdown } from '@/components/common/Dropdown'
import { EmptyState } from '@/components/common/EmptyState'
import { Icon } from '@/components/common/Icon'
import { Menu } from '@/components/common/Menu'
import { Status } from '@/components/common/Status'
import { Table } from '@/components/common/Table'
import { Text } from '@/components/common/Text'
import { Time } from '@/components/common/Time'
import { RoleAssignments } from '@/components/team/RoleAssignments'
import { ResendOrgInviteButton } from '@/components/team/ResendOrgInvite'
import { RevokeOrgInviteButton } from '@/components/team/RevokeOrgInvite'
import type { TOrgInvite, TRoleDefinitionView } from '@/types'
import { inviteAssignments } from '@/utils/invite-bindings'

export interface IInvitedUsers {
  invites: TOrgInvite[]
  roles: TRoleDefinitionView[]
  roleTitles: (roleType: string | undefined) => string
  isLoading: boolean
  isError: boolean
  onRetry?: () => void
  isRetrying?: boolean
  rolesError?: boolean
  onRetryRoles?: () => void
  isRetryingRoles?: boolean
}

const ActionCell = ({ invite }: { invite: TOrgInvite }) => (
  <Dropdown
    id={`invite-action-${invite?.id}`}
    buttonText={<Icon variant="DotsThreeIcon" size={20} weight="bold" />}
    hideIcon
    variant="ghost"
    buttonClassName="!p-1"
    alignment="right"
  >
    <Menu>
      <span>
        <ResendOrgInviteButton invite={invite} isMenuButton />
      </span>
      <span>
        <RevokeOrgInviteButton invite={invite} isMenuButton />
      </span>
    </Menu>
  </Dropdown>
)

export const InvitedUsers = ({
  invites,
  roles,
  roleTitles,
  isLoading,
  isError,
  onRetry,
  isRetrying,
  rolesError,
  onRetryRoles,
  isRetryingRoles,
}: IInvitedUsers) => {
  const pendingInvites = useMemo(
    () => invites?.filter((invite) => invite?.status !== 'accepted') ?? [],
    [invites]
  )

  const columns = useMemo<ColumnDef<TOrgInvite, unknown>[]>(
    () => [
      {
        accessorKey: 'email',
        header: 'Email',
        cell: ({ row }) => <Text variant="body">{row.original?.email}</Text>,
      },
      {
        id: 'role',
        header: 'Role assignments',
        enableSorting: false,
        cell: ({ row }) => (
          <RoleAssignments
            assignments={inviteAssignments(row.original, roles, roleTitles)}
          />
        ),
      },
      {
        accessorKey: 'status',
        header: 'Status',
        enableSorting: false,
        cell: ({ row }) => (
          <Status variant="badge" status={row.original?.status} />
        ),
      },
      {
        accessorKey: 'created_at',
        header: 'Invited',
        meta: { defaultHidden: true },
        cell: ({ row }) =>
          row.original?.created_at ? (
            <Time time={row.original.created_at} format="relative" />
          ) : (
            <Text theme="neutral">—</Text>
          ),
      },
      {
        id: 'more-options',
        header: '',
        enableSorting: false,
        cell: ({ row }) => <ActionCell invite={row.original} />,
      },
    ],
    [roles, roleTitles]
  )

  if (isError)
    return <InvitedUsersError onRetry={onRetry} isRetrying={isRetrying} />

  return (
    <div className="flex flex-col gap-4">
      {rolesError ? (
        <Banner theme="warn">
          <div className="flex flex-col items-start gap-2">
            <Text>Unable to load role details</Text>
            <Text variant="subtext">
              Invites are listed, but their roles show as unknown until the role
              catalog loads.
            </Text>
            {onRetryRoles ? (
              <Button
                type="button"
                disabled={isRetryingRoles}
                onClick={onRetryRoles}
              >
                {isRetryingRoles ? 'Retrying...' : 'Retry'}
              </Button>
            ) : null}
          </div>
        </Banner>
      ) : null}
      <Table<TOrgInvite>
        tableId="team-invites"
        columns={columns}
        data={pendingInvites}
        enableSearch={false}
        isLoading={isLoading}
        skeletonRows={2}
        emptyStateProps={{
          variant: 'table',
          emptyTitle: 'No active invites',
          emptyMessage: 'No outstanding invites to this org.',
        }}
      />
    </div>
  )
}

export const InvitedUsersError = ({
  message = 'Try loading the invites again.',
  title = 'Unable to load user invites',
  onRetry,
  isRetrying,
}: {
  message?: string
  title?: string
  onRetry?: () => void
  isRetrying?: boolean
}) => {
  return (
    <EmptyState
      variant="table"
      emptyMessage={message}
      emptyTitle={title}
      action={
        onRetry ? (
          <Button onClick={onRetry} disabled={isRetrying}>
            {isRetrying ? 'Retrying...' : 'Retry'}
          </Button>
        ) : undefined
      }
    />
  )
}

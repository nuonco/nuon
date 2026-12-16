import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { useOrg } from '@/hooks/use-org'
import { useRoleDefinitions, useRoleTitles } from '@/hooks/use-roles'
import { getOrgInvites } from '@/lib'
import { InvitedUsers } from './InvitedUsers'

export const InvitedUsersContainer = ({
  shouldPoll = false,
  pollInterval = 20000,
}: {
  shouldPoll?: boolean
  pollInterval?: number
}) => {
  const { org } = useOrg()
  const roleTitles = useRoleTitles()
  const rolesQuery = useRoleDefinitions()

  const invitesQuery = useQuery({
    placeholderData: keepPreviousData,
    queryKey: ['org-invites', org?.id],
    queryFn: () => getOrgInvites({ orgId: org.id }),
    refetchInterval: shouldPoll ? pollInterval : false,
    enabled: !!org?.id,
  })

  const invitesFailed = !invitesQuery.data && invitesQuery.isError
  const rolesFailed = !rolesQuery.data && rolesQuery.isError

  return (
    <InvitedUsers
      invites={invitesQuery.data ?? []}
      roles={rolesQuery.data ?? []}
      roleTitles={roleTitles}
      isLoading={invitesQuery.isLoading || rolesQuery.isLoading}
      isError={invitesFailed}
      onRetry={() => void invitesQuery.refetch()}
      isRetrying={invitesFailed && invitesQuery.isFetching}
      rolesError={rolesFailed}
      onRetryRoles={() => void rolesQuery.refetch()}
      isRetryingRoles={rolesFailed && rolesQuery.isFetching}
    />
  )
}

import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { useOrg } from '@/hooks/use-org'
import { useRoleTitles } from '@/hooks/use-roles'
import { getOrgInvites, listRoleDefinitions } from '@/lib'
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

  const {
    data: roles,
    isLoading: rolesLoading,
    isError: rolesError,
    isFetching: rolesFetching,
    refetch: retryRoles,
  } = useQuery({
    queryKey: ['role-definitions', org?.id],
    queryFn: () => listRoleDefinitions({ orgId: org.id }),
    enabled: !!org?.id,
  })

  const {
    data: invites,
    isLoading,
    isError,
    isFetching,
    refetch: retryInvites,
  } = useQuery({
    placeholderData: keepPreviousData,
    queryKey: ['org-invites', org?.id],
    queryFn: () => getOrgInvites({ orgId: org.id }),
    refetchInterval: shouldPoll ? pollInterval : false,
    enabled: !!org?.id,
  })

  return (
    <InvitedUsers
      invites={invites ?? []}
      roles={roles ?? []}
      roleTitles={roleTitles}
      isLoading={isLoading || rolesLoading}
      isError={isError || rolesError}
      errorTitle={rolesError ? 'Unable to load invite roles' : undefined}
      isRetrying={isFetching || rolesFetching}
      onRetry={() => {
        if (rolesError) void retryRoles()
        if (isError) void retryInvites()
      }}
    />
  )
}

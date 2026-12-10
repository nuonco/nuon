import { useState } from 'react'
import {
  keepPreviousData,
  useMutation,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query'
import { Button, type IButtonAsButton } from '@/components/common/Button'
import { Icon } from '@/components/common/Icon'
import { Text } from '@/components/common/Text'
import { Toast } from '@/components/surfaces/Toast'
import { useAuth } from '@/hooks/use-auth'
import { useOrg } from '@/hooks/use-org'
import { useToast } from '@/hooks/use-toast'
import { useSurfaces } from '@/hooks/use-surfaces'
import {
  getApps,
  getInstalls,
  getOrgInvites,
  inviteUserScoped,
  listRoleDefinitions,
  resendOrgInvite,
} from '@/lib'
import { trackEvent } from '@/lib/posthog-analytics'
import type { TInviteScopeKind } from '@/utils/invite-bindings'
import { InviteUserModal } from './InviteUser'
import type { InviteUserValues } from './schema'

const fetchAll = async <T,>(
  fetchPage: (page: { limit: number; offset: number }) => Promise<{
    data: T[]
    pagination: { hasNext: boolean; limit: number }
  }>
) => {
  const items: T[] = []
  let offset = 0
  let hasNext = true
  while (hasNext) {
    const page = await fetchPage({ limit: 100, offset })
    items.push(...(page.data ?? []))
    hasNext = page.pagination.hasNext
    offset += page.pagination.limit
  }
  return items
}

const InviteUserModalContainer = (props: Record<string, any>) => {
  const { user } = useAuth()
  const { org } = useOrg()
  const { removeModal } = useSurfaces()
  const { addToast } = useToast()
  const queryClient = useQueryClient()
  const [scopeKind, setScopeKind] = useState<TInviteScopeKind>('org')

  const {
    data: roles,
    isFetching: rolesLoading,
    error: rolesError,
    refetch: retryRoles,
  } = useQuery({
    queryKey: ['role-definitions', org?.id],
    queryFn: () => listRoleDefinitions({ orgId: org.id }),
    enabled: !!org?.id,
  })

  const {
    data: apps,
    isFetching: appsLoading,
    error: appsError,
    refetch: retryApps,
  } = useQuery({
    queryKey: ['invite-scope-apps', org?.id],
    queryFn: () => fetchAll((page) => getApps({ orgId: org.id, ...page })),
    enabled: !!org?.id && scopeKind === 'app',
  })

  const {
    data: installs,
    isFetching: installsLoading,
    error: installsError,
    refetch: retryInstalls,
  } = useQuery({
    queryKey: ['invite-scope-installs', org?.id],
    queryFn: () => fetchAll((page) => getInstalls({ orgId: org.id, ...page })),
    enabled: !!org?.id && scopeKind === 'install',
  })

  const { data: invites } = useQuery({
    placeholderData: keepPreviousData,
    queryKey: ['org-invites', org?.id],
    queryFn: () => getOrgInvites({ orgId: org.id }),
    enabled: !!org?.id,
  })

  const { mutate, isPending, error } = useMutation({
    mutationFn: ({ email, roleId, scopeKind, scopeId }: InviteUserValues) =>
      inviteUserScoped({
        body: {
          email: email.trim(),
          bindings: [
            { role_id: roleId, scope: { kind: scopeKind, id: scopeId } },
          ],
        },
        orgId: org.id,
      }),
    onSuccess: (_data, { email, roleId, scopeKind }) => {
      trackEvent({
        event: 'user_invite',
        status: 'ok',
        user,
        props: { roleId, scopeKind },
      })
      queryClient.invalidateQueries({ queryKey: ['org-invites', org?.id] })
      addToast(
        <Toast heading="Invitation sent" theme="success">
          <Text>An invitation has been sent to {email}.</Text>
        </Toast>
      )
      removeModal(props.modalId)
    },
    onError: (err: any, { email, roleId, scopeKind }) => {
      trackEvent({
        event: 'user_invite',
        status: 'error',
        user,
        props: { roleId, scopeKind, err: err?.error },
      })
      addToast(
        <Toast heading="Invite failed" theme="error">
          <Text>
            There was an error inviting {email} to {org.name}.
          </Text>
        </Toast>
      )
    },
  })

  const { mutate: resend, isPending: isResendPending } = useMutation({
    mutationFn: ({ inviteId }: { inviteId: string }) =>
      resendOrgInvite({ inviteId, orgId: org.id }),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['org-invites', org?.id] })
      addToast(
        <Toast heading="Invite resent" theme="success">
          <Text>The invitation has been resent.</Text>
        </Toast>
      )
      removeModal(props.modalId)
    },
    onError: () => {
      addToast(
        <Toast heading="Resend failed" theme="error">
          <Text>Failed to resend the invite.</Text>
        </Toast>
      )
    },
  })

  return (
    <InviteUserModal
      isPending={isPending}
      isResendPending={isResendPending}
      error={error}
      invites={invites}
      orgId={org?.id ?? ''}
      roles={roles ?? []}
      rolesLoading={rolesLoading}
      rolesError={rolesError}
      onRetryRoles={() => void retryRoles()}
      apps={apps}
      installs={installs}
      resourcesError={scopeKind === 'app' ? appsError : installsError}
      onRetryResources={() => {
        if (scopeKind === 'app') void retryApps()
        if (scopeKind === 'install') void retryInstalls()
      }}
      resourcesLoading={
        (scopeKind === 'app' && appsLoading) ||
        (scopeKind === 'install' && installsLoading)
      }
      onScopeKindChange={setScopeKind}
      onSubmit={(values) => mutate(values)}
      onResend={(inviteId) => resend({ inviteId })}
      {...props}
    />
  )
}

export const InviteUserButton = ({
  ...props
}: Omit<IButtonAsButton, 'children'>) => {
  const { addModal } = useSurfaces()
  const modal = <InviteUserModalContainer />

  return (
    <Button variant="secondary" onClick={() => addModal(modal)} {...props}>
      {!props?.isMenuButton ? <Icon variant="UserPlusIcon" /> : null}
      Invite user
      {props?.isMenuButton ? <Icon variant="UserPlusIcon" /> : null}
    </Button>
  )
}

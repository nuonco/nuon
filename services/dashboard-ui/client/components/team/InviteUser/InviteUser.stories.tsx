export default {
  title: 'Features / Team / Invite user',
}

import { useState } from 'react'
import { ModalStory } from '@/components/__stories__/helpers'
import type { IModal } from '@/components/surfaces/Modal'
import {
  inviteApps,
  inviteInstalls,
  inviteRoles,
} from '@/lib/fixtures/invite-roles'
import type { TAPIError, TOrgInvite } from '@/types'
import { InviteUserModal } from './InviteUser'

const noop = () => {}

const base = {
  orgId: 'org-acme',
  isPending: false,
  error: null,
  roles: inviteRoles,
  apps: inviteApps,
  installs: inviteInstalls,
  onSubmit: noop,
}

const pendingInvites = [
  {
    id: 'invxxxxxxxxxxxxxxxxxxxxxxxx',
    email: 'existing@example.com',
    status: 'pending',
    bindings: [
      {
        role_id: 'role-app-editor',
        scope: { kind: 'app', id: 'app-acme-api' },
      },
    ],
  },
] as TOrgInvite[]

export const Default = () => (
  <ModalStory>
    <InviteUserModal {...base} />
  </ModalStory>
)

export const LoadingRoles = () => (
  <ModalStory>
    <InviteUserModal {...base} roles={[]} rolesLoading />
  </ModalStory>
)

const QueryFailureModal = ({
  resourceFailure,
  ...props
}: Omit<IModal, 'onSubmit'> & { resourceFailure?: boolean }) => {
  const [failed, setFailed] = useState(true)
  const failure = failed
    ? {
        error: 'Service unavailable',
        description: 'The server is temporarily unavailable. Try again.',
        user_error: true,
      }
    : null
  return (
    <InviteUserModal
      {...base}
      {...props}
      roles={resourceFailure || !failed ? inviteRoles : []}
      rolesError={resourceFailure ? null : failure}
      resourcesError={resourceFailure ? failure : null}
      apps={failed ? undefined : inviteApps}
      installs={failed ? undefined : inviteInstalls}
      onRetryRoles={() => setFailed(false)}
      onRetryResources={() => setFailed(false)}
    />
  )
}

export const RolesError = () => (
  <ModalStory>
    <QueryFailureModal />
  </ModalStory>
)

export const ResourcesError = () => (
  <ModalStory>
    <QueryFailureModal resourceFailure />
  </ModalStory>
)

export const Pending = () => (
  <ModalStory>
    <InviteUserModal {...base} isPending />
  </ModalStory>
)

export const AccessError = () => (
  <ModalStory>
    <InviteUserModal
      {...base}
      error={
        {
          error: 'role_exceeds_caller_authority',
          code: 'role_exceeds_caller_authority',
          description: 'cannot grant org.member.add without org-wide authority',
          user_error: true,
          status: 403,
        } as TAPIError
      }
    />
  </ModalStory>
)

export const ExistingInvite = () => (
  <ModalStory>
    <InviteUserModal
      {...base}
      isResendPending={false}
      invites={pendingInvites}
      onResend={noop}
    />
  </ModalStory>
)

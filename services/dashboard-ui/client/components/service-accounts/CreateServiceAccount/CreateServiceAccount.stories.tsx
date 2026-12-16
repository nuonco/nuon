export default {
  title: 'Features / Service accounts / Create service account',
}

import { ModalStory } from '@/components/__stories__/helpers'
import {
  inviteApps,
  inviteInstalls,
  inviteRoles,
} from '@/lib/fixtures/invite-roles'
import { CreateServiceAccountModal } from './CreateServiceAccount'

const noop = () => {}

const base = {
  orgId: 'org-acme',
  roles: inviteRoles,
  apps: inviteApps,
  installs: inviteInstalls,
  isPending: false,
  error: null,
  onSubmit: noop,
}

export const Default = () => (
  <ModalStory>
    <CreateServiceAccountModal {...base} />
  </ModalStory>
)

export const RolesLoading = () => (
  <ModalStory>
    <CreateServiceAccountModal {...base} roles={[]} rolesLoading />
  </ModalStory>
)

export const RolesFailed = () => (
  <ModalStory>
    <CreateServiceAccountModal
      {...base}
      roles={[]}
      rolesError={{
        error: 'Service unavailable',
        description: 'The server is temporarily unavailable. Try again.',
        user_error: true,
      }}
      onRetryRoles={noop}
    />
  </ModalStory>
)

export const Pending = () => (
  <ModalStory>
    <CreateServiceAccountModal {...base} isPending />
  </ModalStory>
)

export const WithError = () => (
  <ModalStory>
    <CreateServiceAccountModal
      {...base}
      error={{
        error: 'Forbidden',
        description: 'You can only grant roles you hold org-wide.',
        user_error: true,
      }}
    />
  </ModalStory>
)

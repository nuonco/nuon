export default {
  title: 'Features / Team / Edit access',
}

import { ModalStory } from '@/components/__stories__/helpers'
import {
  accessRoles,
  accountAccess,
  inertBinding,
} from '@/lib/fixtures/account-access'
import { inviteApps, inviteInstalls } from '@/lib/fixtures/invite-roles'
import { EditAccessModal } from './EditAccess'

const noop = () => {}

const base = {
  accountEmail: 'alex@example.com',
  orgId: 'org-acme',
  access: accountAccess,
  roles: accessRoles,
  apps: inviteApps,
  installs: inviteInstalls,
  isPending: false,
  error: null,
  onSave: noop,
}

export const Default = () => (
  <ModalStory>
    <EditAccessModal {...base} />
  </ModalStory>
)

export const MissingScope = () => (
  <ModalStory>
    <EditAccessModal
      {...base}
      access={{
        ...accountAccess,
        bindings: [...(accountAccess.bindings ?? []), inertBinding],
      }}
    />
  </ModalStory>
)

export const ReadOnly = () => (
  <ModalStory>
    <EditAccessModal
      {...base}
      access={{
        ...accountAccess,
        manage: { allowed: false, reason: 'self_edit_forbidden' },
      }}
    />
  </ModalStory>
)

export const Loading = () => (
  <ModalStory>
    <EditAccessModal {...base} access={undefined} accessLoading />
  </ModalStory>
)

export const LoadError = () => (
  <ModalStory>
    <EditAccessModal
      {...base}
      access={undefined}
      accessError={{
        error: 'Internal error',
        description: 'The access snapshot could not be loaded.',
        user_error: false,
      }}
      onRetryAccess={noop}
    />
  </ModalStory>
)

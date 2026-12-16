export default {
  title: 'Features / API tokens / Create API token',
}

import { ModalStory } from '@/components/__stories__/helpers'
import {
  inviteApps,
  inviteInstalls,
  inviteRoles,
} from '@/lib/fixtures/invite-roles'
import { CreateApiTokenModal } from './CreateApiToken'

const noop = () => {}

const scopeSources = {
  orgId: 'org-acme',
  roles: inviteRoles,
  apps: inviteApps,
  installs: inviteInstalls,
}

export const Default = () => (
  <ModalStory>
    <CreateApiTokenModal
      isPending={false}
      error={null}
      createdToken={null}
      {...scopeSources}
      onSubmit={noop}
      onDone={noop}
    />
  </ModalStory>
)

export const RolesLoading = () => (
  <ModalStory>
    <CreateApiTokenModal
      isPending={false}
      error={null}
      createdToken={null}
      {...scopeSources}
      roles={[]}
      rolesLoading={true}
      onSubmit={noop}
      onDone={noop}
    />
  </ModalStory>
)

export const Pending = () => (
  <ModalStory>
    <CreateApiTokenModal
      isPending={true}
      error={null}
      createdToken={null}
      {...scopeSources}
      onSubmit={noop}
      onDone={noop}
    />
  </ModalStory>
)

export const Created = () => (
  <ModalStory>
    <CreateApiTokenModal
      isPending={false}
      error={null}
      createdToken="nuon_tok_abc123def456ghi789"
      {...scopeSources}
      onSubmit={noop}
      onDone={noop}
    />
  </ModalStory>
)

export const WithError = () => (
  <ModalStory>
    <CreateApiTokenModal
      isPending={false}
      error={{ error: 'name is required', description: '', user_error: true }}
      createdToken={null}
      {...scopeSources}
      onSubmit={noop}
      onDone={noop}
    />
  </ModalStory>
)

export const AccountCreatedTokenFailed = () => (
  <ModalStory>
    <CreateApiTokenModal
      isPending={false}
      error={{
        error: 'Service unavailable',
        description: 'The server is temporarily unavailable. Try again.',
        user_error: true,
      }}
      createdAccount={{ id: 'acct-acme-ci', name: 'acme-ci' }}
      createdToken={null}
      {...scopeSources}
      onSubmit={noop}
      onDone={noop}
    />
  </ModalStory>
)

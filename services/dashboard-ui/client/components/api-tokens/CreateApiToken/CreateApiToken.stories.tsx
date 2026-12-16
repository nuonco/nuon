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
      accountCreatedError={null}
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
      accountCreatedError={null}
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
      accountCreatedError={null}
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
      accountCreatedError={null}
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
      accountCreatedError={null}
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
      error={null}
      accountCreatedError="acme-ci was created as a service account, but creating a token for it failed."
      createdToken={null}
      {...scopeSources}
      onSubmit={noop}
      onDone={noop}
    />
  </ModalStory>
)

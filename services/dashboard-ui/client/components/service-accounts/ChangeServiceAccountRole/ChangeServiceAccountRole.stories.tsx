export default {
  title: 'Features / Service accounts / Change service account role',
}

import { ModalStory } from '@/components/__stories__/helpers'
import { ChangeServiceAccountRoleModal } from './ChangeServiceAccountRole'

const noop = () => {}

const roleOptions = [
  { value: 'org_admin', label: 'Admin' },
  { value: 'org_read_only', label: 'Read-only' },
]

export const Default = () => (
  <ModalStory>
    <ChangeServiceAccountRoleModal
      accountIdentity="svc-ci-deploy@example.com"
      currentRole="org_admin"
      roleOptions={roleOptions}
      isPending={false}
      error={null}
      onSubmit={noop}
    />
  </ModalStory>
)

export const Pending = () => (
  <ModalStory>
    <ChangeServiceAccountRoleModal
      accountIdentity="svc-ci-deploy@example.com"
      currentRole="org_read_only"
      roleOptions={roleOptions}
      isPending={true}
      error={null}
      onSubmit={noop}
    />
  </ModalStory>
)

export const WithError = () => (
  <ModalStory>
    <ChangeServiceAccountRoleModal
      accountIdentity="svc-ci-deploy@example.com"
      currentRole="org_admin"
      roleOptions={roleOptions}
      isPending={false}
      error={{ error: 'Cannot change role', description: '', user_error: true }}
      onSubmit={noop}
    />
  </ModalStory>
)

export const NoOrgPreset = () => (
  <ModalStory>
    <ChangeServiceAccountRoleModal
      accountIdentity="scoped-bot@example.com"
      currentRole=""
      roleOptions={roleOptions}
      isPending={false}
      error={null}
      onSubmit={noop}
    />
  </ModalStory>
)

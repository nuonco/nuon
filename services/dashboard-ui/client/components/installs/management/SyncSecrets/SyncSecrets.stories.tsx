export default {
  title: 'Features / Installs / Management / Sync secrets',
}

import { RoleSelector } from '@/components/roles/RoleSelector/RoleSelector'
import { ModalStory } from '@/components/__stories__/helpers'
import { SyncSecretsModal } from './SyncSecrets'

const noop = () => {}

const mockRoles = [
  { name: 'install-provision', role_type: 'provision' as const, default: true },
  { name: 'install-secrets', role_type: 'custom' as const },
]

const roleSelector = ({
  value,
  onChange,
}: {
  value: string
  onChange: (value: string) => void
}) => (
  <RoleSelector
    roles={mockRoles}
    isLoading={false}
    isError={false}
    value={value}
    onChange={onChange}
    name="role"
  />
)

export const Default = () => (
  <ModalStory>
    <SyncSecretsModal installName="prod-acme" isPending={false} error={null} onSubmit={noop} roleSelector={roleSelector} />
  </ModalStory>
)

export const Loading = () => (
  <ModalStory>
    <SyncSecretsModal installName="prod-acme" isPending={true} error={null} onSubmit={noop} roleSelector={roleSelector} />
  </ModalStory>
)

export const WithError = () => (
  <ModalStory>
    <SyncSecretsModal installName="prod-acme" isPending={false} error={{ error: 'Something went wrong' }} onSubmit={noop} roleSelector={roleSelector} />
  </ModalStory>
)

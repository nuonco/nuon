import { ToggleButton } from '@/components/common/ToggleButton'
import type { TInstallRolesConfigSource } from '@/lib/ctl-api/installs/get-latest-install-roles'

const OPTIONS: {
  value: TInstallRolesConfigSource
  label: string
  description: string
}[] = [
  {
    value: 'active',
    label: 'Active config',
    description: "Roles on the install's current app config.",
  },
  {
    value: 'applied_stack',
    label: 'Applied stack',
    description:
      'Roles on the app config the last stack version was applied with.',
  },
]

export const InstallRolesConfigSource = ({
  value,
  onChange,
}: {
  value: TInstallRolesConfigSource
  onChange: (value: TInstallRolesConfigSource) => void
}) => (
  <ToggleButton
    label="Role config source"
    value={value}
    onChange={onChange}
    options={OPTIONS}
  />
)

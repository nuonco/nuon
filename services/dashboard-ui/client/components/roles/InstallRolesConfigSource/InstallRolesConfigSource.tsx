import { ToggleButton } from '@/components/common/ToggleButton'
import type { TInstallRolesConfigSource } from '@/lib/ctl-api/installs/get-latest-install-roles'

const OPTIONS: {
  value: TInstallRolesConfigSource
  label: string
  description: string
}[] = [
  {
    value: 'active',
    label: 'Current run',
    description: "Roles from this install's current branch run.",
  },
  {
    value: 'applied_stack',
    label: 'Applied stack',
    description:
      'Roles from the branch run used for the last applied stack version.',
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

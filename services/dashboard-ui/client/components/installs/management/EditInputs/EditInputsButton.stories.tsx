export default {
  title: 'Features / Installs / Management / Edit inputs button',
}

import type { ReactNode } from 'react'
import { Button } from '@/components/common/Button'
import { Icon } from '@/components/common/Icon'
import { Text } from '@/components/common/Text'
import { EditInputsButton } from '@/components/installs/management/EditInputs'
import {
  cliManagedInstall,
  dashboardNoneInstall,
  dashboardPreviousInstall,
  gitManagedInstall,
  type TManagedByInstall,
} from '@/components/installs/management/EnableConfigSync/managed-by-fixtures'
import { InstallContext } from '@/providers/install-provider'

const noop = () => {}

const StateFrame = ({
  install,
  note,
  children,
}: {
  install: TManagedByInstall
  note: string
  children: ReactNode
}) => (
  <InstallContext.Provider value={{ install, labelColors: {}, refresh: noop }}>
    <div className="flex flex-col gap-4 p-6 max-w-md">
      {children}
      <Text variant="subtext" theme="neutral">
        {note}
      </Text>
    </div>
  </InstallContext.Provider>
)

// Story-only mirror of the target lock. Production EditInputsButton only locks
// managed_by === 'nuon/cli/install-config', so git-managed installs are enabled
// there today. Remove this wrapper once the production check covers git.
const TargetLockedEditInputsButton = () => (
  <Button
    disabled
    tooltipProps={{
      tipContent: 'Managed by config. Disable config sync to edit.',
      position: 'left',
      tipContentClassName:
        '!whitespace-normal !w-auto max-w-[200px] text-xs',
      className: 'w-full',
    }}
  >
    <Icon variant="PencilSimpleLineIcon" />
    Edit inputs
  </Button>
)

export const GitManaged = () => (
  <StateFrame
    install={gitManagedInstall}
    note="Locked (target). Production enables this button for git-managed installs today."
  >
    <TargetLockedEditInputsButton />
  </StateFrame>
)

export const CliManaged = () => (
  <StateFrame
    install={cliManagedInstall}
    note="Locked: tooltip 'Managed by config. Disable config sync to edit.'"
  >
    <EditInputsButton />
  </StateFrame>
)

export const DashboardWithPrevious = () => (
  <StateFrame
    install={dashboardPreviousInstall}
    note="Enabled: dashboard-managed installs can edit inputs."
  >
    <EditInputsButton />
  </StateFrame>
)

export const DashboardNoneSaved = () => (
  <StateFrame
    install={dashboardNoneInstall}
    note="Enabled: dashboard-managed installs can edit inputs."
  >
    <EditInputsButton />
  </StateFrame>
)

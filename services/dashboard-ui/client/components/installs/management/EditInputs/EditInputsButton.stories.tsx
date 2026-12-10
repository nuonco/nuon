export default {
  title: 'Features / Installs / Management / Edit inputs button',
}

import type { ReactNode } from 'react'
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

export const GitManaged = () => (
  <StateFrame
    install={gitManagedInstall}
    note="Locked: tooltip 'Managed by config. Disable config sync to edit.'"
  >
    <EditInputsButton />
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

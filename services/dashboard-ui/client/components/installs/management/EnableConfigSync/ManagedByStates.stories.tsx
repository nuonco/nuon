export default {
  title: 'Features / Installs / Management / Config sync states',
}

import type { ReactNode } from 'react'
import { ModalStory } from '@/components/__stories__/helpers'
import { Text } from '@/components/common/Text'
import { EnableConfigSyncButton } from '@/components/installs/management/EnableConfigSync'
import { InstallContext } from '@/providers/install-provider'
import { DisableConfigSyncModal, EnableConfigSyncModal } from './EnableConfigSync'
import {
  cliManagedInstall,
  dashboardNoneInstall,
  dashboardPreviousInstall,
  gitManagedInstall,
  type TManagedByInstall,
} from './managed-by-fixtures'

const noop = () => {}

const StateFrame = ({
  install,
  children,
  patch,
}: {
  install: TManagedByInstall
  children: ReactNode
  patch: string
}) => (
  <InstallContext.Provider value={{ install, labelColors: {}, refresh: noop }}>
    <div className="flex flex-col gap-4 p-6 max-w-2xl">
      <div className="flex flex-wrap items-center gap-4">{children}</div>
      <Text variant="subtext" theme="neutral">
        Toggle PATCH body: <span className="font-mono">{patch}</span>
      </Text>
    </div>
  </InstallContext.Provider>
)

// The real EnableConfigSyncButton picks its label from managed_by alone, so a
// git-managed install reads "Enable config sync" today. The target label for
// git-managed installs is "Disable config sync"; the modal shown next to it is the target.
export const GitManaged = () => (
  <StateFrame
    install={gitManagedInstall}
    patch='{"managed_by":"nuon/dashboard","previous_managed_by":"nuon/git/install-config"}'
  >
    <EnableConfigSyncButton />
    <ModalStory label="Open disable modal (target)">
      <DisableConfigSyncModal
        installName="prod-acme"
        isPending={false}
        error={null}
        onSubmit={noop}
      />
    </ModalStory>
  </StateFrame>
)

// Off from CLI is not in the spec. This assumes the same shape with the CLI value saved as previous.
export const CliManaged = () => (
  <StateFrame
    install={cliManagedInstall}
    patch='{"managed_by":"nuon/dashboard","previous_managed_by":"nuon/cli/install-config"} (assumed)'
  >
    <EnableConfigSyncButton />
    <ModalStory label="Open disable modal">
      <DisableConfigSyncModal
        installName="prod-acme"
        isPending={false}
        error={null}
        onSubmit={noop}
      />
    </ModalStory>
  </StateFrame>
)

export const DashboardWithPrevious = () => (
  <StateFrame
    install={dashboardPreviousInstall}
    patch='{"managed_by":"nuon/git/install-config","previous_managed_by":""}'
  >
    <EnableConfigSyncButton />
    <ModalStory label="Open enable modal">
      <EnableConfigSyncModal isPending={false} error={null} onSubmit={noop} />
    </ModalStory>
  </StateFrame>
)

// Nothing saved and no app_branch_id, so the restore target is CLI.
export const DashboardNoneSaved = () => (
  <StateFrame
    install={dashboardNoneInstall}
    patch='{"managed_by":"nuon/cli/install-config","previous_managed_by":""}'
  >
    <EnableConfigSyncButton />
    <ModalStory label="Open enable modal">
      <EnableConfigSyncModal isPending={false} error={null} onSubmit={noop} />
    </ModalStory>
  </StateFrame>
)

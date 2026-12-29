export default {
  title: 'Features / Installs / Actions / Row actions',
}

import { InstallActionRowActions } from './InstallActionRowActions'

const noop = () => undefined

export const Runnable = () => (
  <InstallActionRowActions
    actionId="act-1"
    canStart
    onRun={noop}
    onViewConfig={noop}
    onViewHistory={noop}
  />
)

export const NoManualTrigger = () => (
  <InstallActionRowActions
    actionId="act-1"
    canStart={false}
    disabledReason="This action does not have a manual trigger."
    onRun={noop}
    onViewConfig={noop}
    onViewHistory={noop}
  />
)

export const Removed = () => (
  <InstallActionRowActions
    actionId="act-1"
    canStart={false}
    disabledReason="This action is no longer in this install's current branch run."
    onRun={noop}
    onViewConfig={noop}
    onViewHistory={noop}
  />
)

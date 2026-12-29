import { InstallActionManualRunModal } from '@/components/actions/InstallActionManualRun'
import { ActionConfigPanel } from '@/components/installs/InstallResourceConfig'
import { Panel } from '@/components/surfaces/Panel'
import { usePanelDeepLinks } from '@/hooks/use-panel-deep-links'
import { useSurfaces } from '@/hooks/use-surfaces'
import type { TAction, TActionConfig } from '@/types'
import { ActionRunHistoryContainer } from './ActionRunHistoryContainer'
import { InstallActionRowActions } from './InstallActionRowActions'

export const InstallActionRowActionsContainer = ({
  action,
  actionId,
  config,
  name,
  removed,
}: {
  action?: TAction
  actionId: string
  config?: TActionConfig
  name: string
  removed?: boolean
}) => {
  const { addModal, addPanel } = useSurfaces()
  const configKey = `action-config-${config?.action_workflow_id ?? name}`
  const historyKey = `action-history-${actionId}`

  usePanelDeepLinks((key) => {
    if (key === configKey) {
      return <ActionConfigPanel config={config} name={name} />
    }
    if (key === historyKey) {
      return (
        <Panel heading={`${name} history`} panelKey={key} size="half">
          <ActionRunHistoryContainer actionId={actionId} name={name} />
        </Panel>
      )
    }
    return null
  })

  const canRun = !!config?.triggers?.some(
    (trigger) => trigger.type === 'manual'
  )
  const canStart = canRun && !removed && !!action && !!config?.id
  const disabledReason = removed
    ? "This action is no longer in this install's current branch run."
    : !canRun
      ? 'This action does not have a manual trigger.'
      : undefined

  return (
    <InstallActionRowActions
      actionId={actionId}
      canStart={canStart}
      disabledReason={disabledReason}
      onRun={() => {
        if (!action || !config?.id) return
        addModal(
          <InstallActionManualRunModal
            action={action}
            actionConfigId={config.id}
          />
        )
      }}
      onViewConfig={() =>
        addPanel(
          <ActionConfigPanel config={config} name={name} />,
          `action-config-${config?.action_workflow_id ?? name}`
        )
      }
      onViewHistory={() =>
        addPanel(
          <Panel
            heading={`${name} history`}
            panelKey={`action-history-${actionId}`}
            size="half"
          >
            <ActionRunHistoryContainer actionId={actionId} name={name} />
          </Panel>,
          `action-history-${actionId}`
        )
      }
    />
  )
}

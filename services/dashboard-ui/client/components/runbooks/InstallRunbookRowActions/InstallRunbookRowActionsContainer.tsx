import { RunbookConfigPanel } from '@/components/installs/InstallResourceConfig'
import { RunbookReadmePanel } from '@/components/runbooks/RunbookReadmePanel'
import { RunRunbookModal } from '@/components/runbooks/RunRunbook'
import { Panel } from '@/components/surfaces/Panel'
import { usePanelDeepLinks } from '@/hooks/use-panel-deep-links'
import { useSurfaces } from '@/hooks/use-surfaces'
import type { TInstallRunbook } from '@/lib/ctl-api/installs/runbooks'
import { InstallRunbookRowActions } from './InstallRunbookRowActions'
import { RunbookRunHistoryContainer } from './RunbookRunHistoryContainer'

export const InstallRunbookRowActionsContainer = ({
  installRunbook,
}: {
  installRunbook: TInstallRunbook
}) => {
  const { addModal, addPanel } = useSurfaces()
  const runbook = installRunbook.runbook
  const runbookId = installRunbook.runbook_id ?? installRunbook.id
  const name = runbook?.name ?? 'Runbook'
  const config = runbook?.configs?.[0]
  const readme = config?.readme
  const configKey = `runbook-config-${config?.runbook_id ?? name}`
  const readmeKey = `runbook-readme-${runbookId}`
  const historyKey = `runbook-history-${runbookId}`

  usePanelDeepLinks((key) => {
    if (key === configKey) {
      return <RunbookConfigPanel config={config} name={name} />
    }
    if (key === readmeKey && readme) {
      return (
        <RunbookReadmePanel
          panelKey={key}
          readme={readme}
          runbookName={name}
          size="half"
        />
      )
    }
    if (key === historyKey) {
      return (
        <Panel heading={`${name} history`} panelKey={key} size="half">
          <RunbookRunHistoryContainer
            runbookId={runbookId}
            runbookName={name}
          />
        </Panel>
      )
    }
    return null
  })

  return (
    <InstallRunbookRowActions
      hasReadme={!!readme}
      onRun={() =>
        addModal(<RunRunbookModal installRunbook={installRunbook} />)
      }
      onViewConfig={() =>
        addPanel(
          <RunbookConfigPanel config={config} name={name} />,
          `runbook-config-${config?.runbook_id ?? name}`
        )
      }
      onViewHistory={() =>
        addPanel(
          <Panel
            heading={`${name} history`}
            panelKey={`runbook-history-${runbookId}`}
            size="half"
          >
            <RunbookRunHistoryContainer
              runbookId={runbookId}
              runbookName={name}
            />
          </Panel>,
          `runbook-history-${runbookId}`
        )
      }
      onViewReadme={() =>
        addPanel(
          <RunbookReadmePanel
            panelKey={`runbook-readme-${runbookId}`}
            readme={readme!}
            runbookName={name}
            size="half"
          />,
          `runbook-readme-${runbookId}`
        )
      }
      runbookId={runbookId}
    />
  )
}

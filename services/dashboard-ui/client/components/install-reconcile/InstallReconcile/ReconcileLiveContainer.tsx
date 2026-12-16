import { Text } from '@/components/common/Text'
import { useOriginHref } from '@/components/install-alignment/LiveBuild'
import { useInstallPage } from '@/hooks/use-install-path'
import { useSurfaces } from '@/hooks/use-surfaces'
import { InstallReconcile, type IInstallReconcile } from './InstallReconcile'
import { CyclePanel } from './CyclePanel'
import { WorkflowProvider } from '@/providers/workflow-provider'
import { DeploymentLiveView } from '@/components/installs/DeploymentLiveView/DeploymentLiveView'
import { Link } from '@/components/common/Link'
import { Loading } from '@/components/common/Loading'

export const ReconcileLiveContainer = (props: IInstallReconcile) => {
  const { href } = useInstallPage()
  const { addPanel } = useSurfaces()
  const originHref = useOriginHref()
  const run = props.data?.latest_run
  return (
    <InstallReconcile
      {...props}
      live
      onCycleChanges={() =>
        run?.id &&
        addPanel(
          <CyclePanel cycleId={run.id} summary={run} fromLive />,
          `cycle-${run.id}`
        )
      }
      renderWorkflow={(workflowId, active, reviewing = false) => (
        <WorkflowProvider
          key={`${workflowId}:${active}`}
          workflowId={workflowId}
          shouldPoll={active}
          loadingElement={<Loading variant="large" />}
        >
          <div className="flex flex-wrap items-center justify-between gap-2">
            <Link href={href(`/workflows/${workflowId}`)}>View workflow</Link>
            {active && run?.status === 'failed-pending-retry' && (
              <Text variant="subtext" theme="neutral">
                Retry uses the pinned changes. Restart uses the latest changes.
              </Text>
            )}
          </div>
          <DeploymentLiveView readOnly={!active || reviewing} />
        </WorkflowProvider>
      )}
      desiredHref={originHref({ run: props.data?.branch_run })}
    />
  )
}

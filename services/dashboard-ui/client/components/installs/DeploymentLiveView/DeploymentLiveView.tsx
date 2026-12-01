import { deploymentSteps } from '@/components/installs/DeploymentDetail/deployment-progress'
import { useStepDetailPanel } from '@/components/workflows/step-details/StepDetailPanel'
import { useWorkflow } from '@/hooks/use-workflow'
import { getStatusTheme } from '@/utils/status-utils'
import { LiveView } from './LiveView'

const TERMINAL_THEMES = new Set(['error', 'success', 'warn'])

export const DeploymentLiveView = () => {
  const { workflow } = useWorkflow()
  const { openPanel } = useStepDetailPanel()

  const generating =
    !workflow?.status?.metadata?.all_steps_loaded &&
    !workflow?.finished &&
    !TERMINAL_THEMES.has(getStatusTheme(workflow?.status?.status ?? ''))

  return (
    <LiveView
      steps={deploymentSteps(workflow)}
      generating={generating}
      onViewPlan={(step) => openPanel(step, true)}
    />
  )
}

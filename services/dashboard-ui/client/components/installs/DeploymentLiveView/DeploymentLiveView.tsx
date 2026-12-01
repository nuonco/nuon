import { deploymentSteps } from '@/components/installs/DeploymentDetail/deployment-progress'
import { useStepDetailPanel } from '@/components/workflows/step-details/StepDetailPanel'
import { useWorkflow } from '@/hooks/use-workflow'
import { LiveView } from './LiveView'

export const DeploymentLiveView = () => {
  const { workflow } = useWorkflow()
  const { openPanel } = useStepDetailPanel()

  return (
    <LiveView
      steps={deploymentSteps(workflow)}
      onViewPlan={(step) => openPanel(step, true)}
    />
  )
}

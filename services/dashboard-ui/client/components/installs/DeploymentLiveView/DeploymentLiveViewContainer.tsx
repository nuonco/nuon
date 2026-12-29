import { deploymentSteps } from '@/components/installs/DeploymentDetail/deployment-progress'
import { useStepDetailPanel } from '@/components/workflows/step-details/StepDetailPanel'
import { useWorkflow } from '@/hooks/use-workflow'
import { getStatusTheme } from '@/utils/status-utils'
import { getStepKind, isRetryChain, retryStepName } from '@/utils/workflow-utils'
import { DeploymentLiveView } from './DeploymentLiveView'

const TERMINAL_THEMES = new Set(['error', 'success', 'warn'])

export const DeploymentLiveViewContainer = ({
  readOnly = false,
}: {
  readOnly?: boolean
}) => {
  const { workflow } = useWorkflow()
  const { openPanel } = useStepDetailPanel()

  const generating =
    !workflow?.status?.metadata?.all_steps_loaded &&
    !workflow?.finished &&
    !TERMINAL_THEMES.has(getStatusTheme(workflow?.status?.status ?? ''))

  const normalized = (workflow?.steps ?? []).map((step) => ({
    ...step,
    name: retryStepName(step.name),
  }))
  const steps = deploymentSteps({ ...workflow, steps: normalized })
  const groups = Object.groupBy(
    normalized.filter((s) => s.execution_type !== 'hidden'),
    (s) => getStepKind(s)
  )
  const attempts = Object.fromEntries(
    steps.flatMap((step) => {
      const chain = groups[getStepKind(step)] ?? []
      if (chain.at(-1)?.id !== step.id || !isRetryChain(chain)) return []
      return [
        [
          step.id,
          chain.slice(0, -1).map((prior, index) => ({
            step: prior,
            number: index + 1,
            status: prior.status?.status ?? 'unknown',
            logs: [],
          })),
        ],
      ]
    })
  )
  return (
    <DeploymentLiveView
      readOnly={readOnly || workflow?.finished}
      steps={steps}
      attempts={attempts}
      generating={generating}
      onViewPlan={(step) =>
        openPanel(step, true, readOnly || workflow?.finished)
      }
    />
  )
}

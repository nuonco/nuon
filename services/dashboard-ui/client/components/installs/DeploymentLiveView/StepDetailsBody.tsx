import { InstallGroupStepDetails } from '@/components/workflows/step-details/install-group-details'
import { RunnerStepDetails } from '@/components/workflows/step-details/RunnerStepDetails'
import { StackStepDetails } from '@/components/workflows/step-details/stack-details/StackStepDetails'
import { VerifyHealthStepDetails } from '@/components/workflows/step-details/verify-health-details'
import type { TWorkflowStep } from '@/types'

export const StepDetailsBody = ({ step }: { step: TWorkflowStep }) => {
  const target = step.step_target_type
  if (target === 'install_stack_versions')
    return <StackStepDetails step={step} />
  if (target === 'runners') return <RunnerStepDetails step={step} />
  if (target === 'install_components')
    return <VerifyHealthStepDetails step={step} />
  if (target === 'app_branches') return <InstallGroupStepDetails step={step} />
  return null
}

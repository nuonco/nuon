export default {
  title: 'Features / Branches / Workflow run steps',
}

import type { TInstallWorkflowStep } from '@/types'
import { WorkflowRunSteps } from './WorkflowRunSteps'

const steps: TInstallWorkflowStep[] = [
  {
    id: 'step-1',
    name: 'commit changes',
    status: { status: 'success' },
    execution_time: 4200,
  } as TInstallWorkflowStep,
  {
    id: 'step-2',
    name: 'sync app config',
    status: { status: 'in-progress' },
    execution_time: 12000,
  } as TInstallWorkflowStep,
  {
    id: 'step-3',
    name: 'deploy install group production',
    status: { status: 'pending' },
  } as TInstallWorkflowStep,
]

export const Default = () => (
  <WorkflowRunSteps
    steps={steps}
    selectedStep={null}
    activeStep={steps[1]}
    status="in-progress"
    onSelectStep={() => {}}
    onJumpToActive={() => {}}
  />
)

export const Loading = () => (
  <WorkflowRunSteps
    steps={[]}
    selectedStep={null}
    status="unknown"
    onSelectStep={() => {}}
    onJumpToActive={() => {}}
    isLoading
  />
)

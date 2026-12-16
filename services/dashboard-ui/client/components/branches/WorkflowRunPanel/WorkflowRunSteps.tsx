import { type Ref } from 'react'
import { Button } from '@/components/common/Button'
import { Text } from '@/components/common/Text'
import { WorkflowStepsPipeline } from '@/components/branches/WorkflowStepsPipeline'
import { WorkflowStepDetail } from '@/components/branches/WorkflowStepDetail'
import type { TInstallWorkflowStep } from '@/types'
import { getWorkflowStepTitle } from '@/utils/workflow-utils'

export interface IWorkflowRunSteps {
  steps: TInstallWorkflowStep[]
  selectedStep: TInstallWorkflowStep | null
  activeStep?: TInstallWorkflowStep
  onSelectStep: (step: TInstallWorkflowStep) => void
  onJumpToActive: () => void
  appBranchId?: string
  appBranchRunId?: string
  status: string
  isLoading?: boolean
  stepDetailRef?: Ref<HTMLDivElement>
}

export const WorkflowRunSteps = ({
  steps,
  selectedStep,
  activeStep,
  onSelectStep,
  onJumpToActive,
  appBranchId,
  appBranchRunId,
  status,
  isLoading = false,
  stepDetailRef,
}: IWorkflowRunSteps) =>
  isLoading ? (
    <Text theme="neutral">Loading workflow run...</Text>
  ) : (
    <>
      <div className="flex min-w-0 flex-col gap-2">
        <div className="flex items-center justify-between gap-3">
          <Text variant="h3" weight="strong">
            Workflow progress
          </Text>
          {activeStep && (
            <Button variant="secondary" onClick={onJumpToActive}>
              Jump to active step
            </Button>
          )}
        </div>
        <WorkflowStepsPipeline
          steps={steps}
          selectedStepId={selectedStep?.id}
          onSelectStep={onSelectStep}
        />
      </div>

      {selectedStep && (
        <div className="flex min-w-0 flex-col gap-2">
          <div
            ref={stepDetailRef}
            className="flex items-baseline gap-3 scroll-mt-4"
          >
            <Text variant="h3" weight="strong">
              Step details
            </Text>
            <Text variant="subtext" theme="neutral">
              {getWorkflowStepTitle(selectedStep)}
            </Text>
          </div>
          <WorkflowStepDetail
            step={selectedStep}
            appBranchId={appBranchId}
            appBranchRunId={appBranchRunId}
            workflowStatus={status}
            onClose={() => {}}
          />
        </div>
      )}
    </>
  )

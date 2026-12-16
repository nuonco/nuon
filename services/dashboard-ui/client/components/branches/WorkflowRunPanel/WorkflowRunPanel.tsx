import { Status } from '@/components/common/Status'
import { Text } from '@/components/common/Text'
import { Panel, type IPanel } from '@/components/surfaces/Panel'
import { WorkflowRunSteps, type IWorkflowRunSteps } from './WorkflowRunSteps'

export interface IWorkflowRunPanel extends IPanel, IWorkflowRunSteps {
  runTitle: string
}

export const WorkflowRunPanel = ({
  steps,
  selectedStep,
  activeStep,
  onSelectStep,
  onJumpToActive,
  appBranchId,
  appBranchRunId,
  runTitle,
  status,
  isLoading = false,
  stepDetailRef,
  ...props
}: IWorkflowRunPanel) => {
  return (
    <Panel
      {...props}
      size="3/4"
      heading={
        <div className="flex items-center gap-2.5 min-w-0">
          <Text variant="base" weight="strong" className="truncate">
            {runTitle}
          </Text>
          <Status status={status} variant="badge" className="shrink-0" />
        </div>
      }
    >
      <WorkflowRunSteps
        steps={steps}
        selectedStep={selectedStep}
        activeStep={activeStep}
        onSelectStep={onSelectStep}
        onJumpToActive={onJumpToActive}
        appBranchId={appBranchId}
        appBranchRunId={appBranchRunId}
        status={status}
        isLoading={isLoading}
        stepDetailRef={stepDetailRef}
      />
    </Panel>
  )
}

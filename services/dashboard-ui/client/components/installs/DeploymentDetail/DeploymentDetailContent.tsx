import type { ReactNode } from 'react'
import { ApprovalBanner } from '@/components/approvals/ApprovalBanner'
import {
  ConfigChangesLoading,
  ConfigChangesViewer,
} from '@/components/branches/ConfigChanges'
import type { IConfigChangesViewer } from '@/components/branches/ConfigChanges/ConfigChangesViewer'
import { Button } from '@/components/common/Button'
import { EmptyState } from '@/components/common/EmptyState'
import { Link } from '@/components/common/Link'
import { SectionHeader } from '@/components/layout/SectionHeader'
import { Text } from '@/components/common/Text'
import { WorkflowChangesSummaryContainer } from '@/components/workflows/WorkflowChangesSummary'
import { WorkflowAlertBanners } from '@/components/workflows/WorkflowDetails'
import { WorkflowInputChanges } from '@/components/workflows/WorkflowInputChanges'
import { WorkflowSteps } from '@/components/workflows/WorkflowSteps'
import { PolicyViolations } from '@/components/workflows/step-details/PolicyViolations'
import { WorkflowActionButtons } from '@/components/workflows/workflow-details/WorkflowActionButtons'
import type { TInstallDeploymentRecord, TWorkflow, TWorkflowStep } from '@/types'
import { getPolicyViolationCounts } from '@/utils/workflow-utils'
import { DeploymentConfigChanges } from './DeploymentConfigChanges'
import {
  deploymentChangeDescription,
  deploymentOutcomes,
  deploymentSteps,
  isAwaitingDeploymentApproval,
} from './deployment-progress'

export const DeploymentTemplateDiff = ({
  isError = false,
  isLoading = false,
  ...viewer
}: {
  isError?: boolean
  isLoading?: boolean
} & Partial<IConfigChangesViewer>) => {
  if (isError)
    return (
      <EmptyState
        variant="diagram"
        emptyTitle="Template updates failed to load"
        emptyMessage="Unable to load this deployment's changes."
      />
    )
  if (isLoading) return <ConfigChangesLoading />
  return (
    <ConfigChangesViewer
      sections={viewer.sections ?? []}
      builds={viewer.builds}
      previousSha={viewer.previousSha}
      sha={viewer.sha}
      message={viewer.message}
      author={viewer.author}
      createdAt={viewer.createdAt}
      baseline={viewer.baseline}
    />
  )
}

export const DeploymentTemplateContent = ({
  deployment,
  isLoading = false,
  isError = false,
  onRetry,
  children,
}: {
  deployment?: TInstallDeploymentRecord
  appId?: string
  installId?: string
  workflow?: TWorkflow
  isLoading?: boolean
  isError?: boolean
  onRetry?: () => void
  children?: ReactNode
}) => {
  const branch = deployment?.app_branch
  if (isLoading) return <Text loading loadingWidth={32} />
  if (isError)
    return (
      <EmptyState
        variant="diagram"
        emptyTitle="Template updates failed to load"
        emptyMessage="Unable to load this deployment's changes."
        action={
          onRetry ? (
            <Button variant="secondary" onClick={onRetry}>
              Try again
            </Button>
          ) : undefined
        }
      />
    )
  if (!branch?.id || !branch.run_id || !children)
    return <DeploymentConfigChanges deployment={deployment} />
  return <>{children}</>
}

export const DeploymentAlerts = ({
  workflow,
  failedSteps,
  hasResponded,
  showApprovals = true,
}: {
  workflow: TWorkflow
  failedSteps: TWorkflowStep[]
  hasResponded: (stepId: string) => boolean
  showApprovals?: boolean
}) => {
  const steps = deploymentSteps(workflow)
  const approvals = steps.filter(
    (step) =>
      isAwaitingDeploymentApproval(step) &&
      step.approval?.type &&
      !['approve-all', 'noop'].includes(step.approval.type) &&
      !hasResponded(step.id)
  )
  const policySteps = steps.filter((step) => {
    const { hasViolations, skipFindings } = getPolicyViolationCounts(step)
    return (
      (hasViolations || skipFindings.length > 0) &&
      !failedSteps.some((failed) => failed.id === step.id)
    )
  })
  return (
    <>
      <WorkflowAlertBanners workflow={workflow} failedSteps={failedSteps} />
      {(showApprovals ? approvals : []).map((step) => (
        <ApprovalBanner key={step.id} step={step} />
      ))}
      {policySteps.length ? (
        <div className="flex shrink-0 flex-col gap-2">
          {policySteps.map((step) => (
            <PolicyViolations key={step.id} step={step} />
          ))}
        </div>
      ) : null}
    </>
  )
}

export const DeploymentWorkflowContent = ({
  workflow,
  name,
  href,
  onWorkflowPage,
}: {
  workflow: TWorkflow
  name: string
  href?: string
  onWorkflowPage: boolean
}) => {
  const hasInputChanges = !!workflow.metadata?.changed_input_values

  return (
    <div className="flex flex-col gap-4">
      {!onWorkflowPage && href ? (
        <Link href={href} textVariant="base">
          {name}
        </Link>
      ) : null}
      {hasInputChanges ? (
        <>
          <SectionHeader
            title="Input changes"
            description="Values changed by this update."
          />
          <WorkflowInputChanges workflow={workflow} empty />
        </>
      ) : null}
      <SectionHeader
        title="Workflow steps"
        description={
          workflow.status?.status === 'error'
            ? undefined
            : workflow.status?.status_human_description
        }
        actions={<WorkflowActionButtons />}
      />
      <WorkflowSteps
        approvalPrompt={workflow.approval_option === 'prompt'}
        planOnly={workflow.plan_only}
      />
    </div>
  )
}

export const DeploymentChangesContent = ({
  deployment,
  workflow,
}: {
  deployment?: TInstallDeploymentRecord
  workflow: TWorkflow
}) => (
  <div className="flex flex-col gap-4">
    <SectionHeader
      title="Change summary"
      description={deploymentChangeDescription(
        workflow,
        deploymentOutcomes(deployment, workflow)
      )}
    />
    <WorkflowChangesSummaryContainer />
  </div>
)

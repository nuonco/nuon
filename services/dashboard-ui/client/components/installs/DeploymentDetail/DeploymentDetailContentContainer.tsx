import { useLocation, useParams } from 'react-router'
import { useMemo } from 'react'
import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { useRunTemplateBuilds } from '@/components/branches/BranchOverview/use-run-template-builds'
import { useBranchConfigSections } from '@/components/branches/BranchRunChangesSummary'
import { configChangesBaseline } from '@/components/branches/ConfigChanges'
import { useInstallLink, useInstallNested } from '@/hooks/use-install-path'
import { useOrg } from '@/hooks/use-org'
import { useRespondedApprovals } from '@/hooks/use-responded-approvals'
import { useWorkflow } from '@/hooks/use-workflow'
import { getBranchWorkflowRun } from '@/lib'
import { isWorkflowPath, workflowPageSuffix } from '@/lib/workflow-href'
import { AppProvider } from '@/providers/app-provider'
import type { TInstallDeploymentRecord, TWorkflow } from '@/types'
import { humanize } from '@/utils/string-utils'
import {
  DeploymentAlerts,
  DeploymentChangesContent,
  DeploymentTemplateContent,
  DeploymentTemplateDiff,
  DeploymentWorkflowContent,
} from './DeploymentDetailContent'
import {
  deploymentBuildChanged,
  deploymentTemplateScope,
} from './deployment-progress'

const DeploymentTemplateDiffContainer = ({
  appId,
  branchId,
  branchRunId,
  deployment,
  installId,
  workflow,
}: {
  appId: string
  branchId: string
  branchRunId: string
  deployment?: TInstallDeploymentRecord
  installId?: string
  workflow?: TWorkflow
}) => {
  const { org } = useOrg()
  const runEnabled = !!org?.id
  const {
    data: branchRun,
    isPending: runPending,
    isPlaceholderData: runPlaceholder,
    isError: runError,
  } = useQuery({
    placeholderData: keepPreviousData,
    queryKey: ['branch-workflow-run', org?.id, appId, branchId, branchRunId],
    queryFn: () =>
      getBranchWorkflowRun({
        orgId: org!.id,
        appId,
        branchId,
        runId: branchRunId,
      }),
    enabled: runEnabled,
  })
  const scope = useMemo(
    () => deploymentTemplateScope(deployment, workflow),
    [deployment, workflow]
  )
  const { metaBuilds, templateBuilds, buildsPending } = useRunTemplateBuilds({
    orgId: org?.id,
    appId,
    branchId,
    branchRunId,
    workflowSteps: branchRun?.steps ?? [],
  })
  const scopedMetaBuilds = useMemo(
    () =>
      metaBuilds.filter((build) =>
        build.component_type === 'sandbox' || build.component_id === 'sandbox'
          ? scope.sections.includes('Sandbox')
          : scope.components.includes(
              build.component_name || build.component_id || ''
            )
      ),
    [metaBuilds, scope]
  )
  const scopedTemplateBuilds = useMemo(
    () =>
      templateBuilds
        .filter((build) =>
          build.kind === 'sandbox'
            ? scope.sections.includes('Sandbox')
            : scope.components.includes(build.name)
        )
        .map((build) => ({
          ...build,
          sourceDiffTarget:
            org?.id &&
            installId &&
            deployment?.id &&
            deploymentBuildChanged(deployment, build.kind, build.name)
              ? {
                  orgId: org.id,
                  installId,
                  workflowId: deployment.id,
                  kind: build.kind,
                  name: build.kind === 'sandbox' ? 'sandbox' : build.name,
                }
              : undefined,
        })),
    [templateBuilds, scope, org?.id, installId, deployment]
  )
  const config = useBranchConfigSections({
    branchId,
    appBranchRunId: branchRunId,
    builds: scopedMetaBuilds,
    scope,
  })
  const commit = config.comparison?.head_run?.vcs_connection_commit

  return (
    <DeploymentTemplateDiff
      isError={config.isError}
      isLoading={
        config.isLoading ||
        (runEnabled && !runError && (runPending || runPlaceholder)) ||
        buildsPending
      }
      sections={config.sections}
      builds={scopedTemplateBuilds}
      previousSha={config.previousSha}
      sha={config.sha}
      message={commit?.message}
      author={commit?.author_name}
      createdAt={config.comparison?.head_run?.created_at}
      baseline={configChangesBaseline(config.comparison, {
        orgId: org?.id,
        appId,
        branchId,
      })}
    />
  )
}

export const DeploymentTemplateContentContainer = ({
  deployment,
  appId,
  installId,
  workflow,
  isLoading = false,
  isError = false,
  onRetry,
}: {
  deployment?: TInstallDeploymentRecord
  appId?: string
  installId?: string
  workflow?: TWorkflow
  isLoading?: boolean
  isError?: boolean
  onRetry?: () => void
}) => {
  const branch = deployment?.app_branch
  const showDiff =
    !isLoading &&
    !isError &&
    !!branch?.id &&
    !!branch.run_id &&
    !!appId
  return (
    <DeploymentTemplateContent
      deployment={deployment}
      appId={appId}
      installId={installId}
      workflow={workflow}
      isLoading={isLoading}
      isError={isError}
      onRetry={onRetry}
    >
      {showDiff ? (
        <AppProvider appId={appId}>
          <DeploymentTemplateDiffContainer
            appId={appId}
            branchId={branch.id}
            branchRunId={branch.run_id!}
            deployment={deployment}
            installId={installId || workflow?.owner_id}
            workflow={workflow}
          />
        </AppProvider>
      ) : undefined}
    </DeploymentTemplateContent>
  )
}

export const DeploymentAlertsContainer = ({
  showApprovals = true,
}: {
  showApprovals?: boolean
}) => {
  const { workflow, failedSteps } = useWorkflow()
  const { hasResponded } = useRespondedApprovals()
  return (
    <DeploymentAlerts
      workflow={workflow}
      failedSteps={failedSteps}
      hasResponded={hasResponded}
      showApprovals={showApprovals}
    />
  )
}

export const DeploymentWorkflowContentContainer = ({
  installId: installIdProp,
}: {
  installId?: string
} = {}) => {
  const { workflow } = useWorkflow()
  const { org } = useOrg()
  const params = useParams()
  const { pathname } = useLocation()
  const nested = useInstallNested()
  const installLink = useInstallLink()
  const installId =
    installIdProp ||
    params.installId ||
    workflow.metadata?.install_id ||
    workflow.owner_id
  const name = workflow.name || humanize(workflow.type) || 'Workflow'
  const href =
    org?.id && installId && workflow.id
      ? installLink({
          orgId: org.id,
          appId: params.appId,
          installId,
          suffix: workflowPageSuffix(workflow.id, nested),
        })
      : ''
  return (
    <DeploymentWorkflowContent
      workflow={workflow}
      name={name}
      href={href}
      onWorkflowPage={isWorkflowPath(pathname, workflow.id)}
    />
  )
}

export const DeploymentChangesContentContainer = ({
  deployment,
}: {
  deployment?: TInstallDeploymentRecord
}) => {
  const { workflow } = useWorkflow()
  return (
    <DeploymentChangesContent deployment={deployment} workflow={workflow} />
  )
}

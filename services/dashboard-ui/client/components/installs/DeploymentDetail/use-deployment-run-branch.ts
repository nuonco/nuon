import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { getAppBranch, getBranchWorkflowRun, getInstallUpdates } from '@/lib'
import type { TInstallDeploymentRecord, TWorkflow } from '@/types'
import { latestBranchConfig } from '@/utils/branch-utils'
import { vcsRepo } from '@/utils/vcs-urls'
import type { TDeploymentBranchMeta } from './DeploymentMeta'
import { isBranchRunDeployment } from './deployment-progress'
import {
  branchFromAppBranchRun,
  deploymentRunBranch,
  type TDeploymentRunBranch,
} from './deployment-run-branch'

export const useDeploymentRunBranch = ({
  orgId,
  appId,
  type,
  installId,
  deployment,
  workflow,
  repo,
}: {
  orgId?: string
  appId?: string
  type?: string
  installId?: string
  deployment?: Pick<TInstallDeploymentRecord, 'app_branch'> | null
  workflow?: TWorkflow | null
  repo?: string
}): TDeploymentBranchMeta | undefined => {
  const ref = deployment?.app_branch
  const needsRun = !workflow?.app_branch_runs?.length && !!ref?.run_id
  const { data: branchWorkflow, isLoading: runLoading } = useQuery({
    placeholderData: keepPreviousData,
    queryKey: ['branch-workflow-run', orgId, appId, ref?.id, ref?.run_id],
    queryFn: () =>
      getBranchWorkflowRun({
        orgId: orgId!,
        appId: appId!,
        branchId: ref!.id,
        runId: ref!.run_id!,
      }),
    enabled: needsRun && !!orgId && !!appId,
  })
  const own = deploymentRunBranch(
    deployment,
    branchWorkflow?.app_branch_runs?.length ? branchWorkflow : workflow
  )
  const needsApplied =
    !isBranchRunDeployment(type) && !needsRun && !own?.sha && !own?.message
  const { data: updates, isLoading: appliedLoading } = useQuery({
    queryKey: ['install-current-app-branch-run', orgId, installId],
    queryFn: () =>
      getInstallUpdates({
        orgId: orgId!,
        installId: installId!,
        page: 0,
        limit: 1,
      }),
    enabled: needsApplied && !!orgId && !!installId,
  })
  const resolved: TDeploymentRunBranch | undefined =
    own?.sha || own?.message
      ? own
      : (branchFromAppBranchRun(updates?.current_app_branch_run) ?? own)
  const needsBranch = !!resolved?.id && (!resolved.name || !resolved.repo)
  const { data: branch } = useQuery({
    queryKey: ['deployment-run-branch', orgId, appId, resolved?.id],
    queryFn: () =>
      getAppBranch({
        orgId: orgId!,
        appId: appId!,
        branchId: resolved!.id,
        latestConfig: true,
      }),
    enabled: needsBranch && !!orgId && !!appId,
  })
  const name = resolved?.name || branch?.name
  const loading = (needsRun && runLoading) || (needsApplied && appliedLoading)
  if ((!resolved || !name) && loading)
    return { name: name || '', isLoading: true }
  if (!resolved || !name) return undefined
  const href =
    orgId && appId
      ? `/${orgId}/apps/${appId}/branches/${resolved.id}`
      : undefined
  return {
    name,
    href,
    runHref:
      href && resolved.runId ? `${href}/runs/${resolved.runId}` : undefined,
    sha: resolved.sha,
    message: resolved.message,
    author: resolved.author,
    avatarUrl: resolved.avatarUrl,
    createdAt: resolved.createdAt,
    repo:
      resolved.repo ||
      (branch ? vcsRepo(latestBranchConfig(branch)) : undefined) ||
      repo,
    isLoading: loading,
  }
}

import { useQuery } from '@tanstack/react-query'
import { branchRunHref } from '@/components/install-alignment/alignment-utils'
import { InstallVersionsTimeline } from '@/components/install-versions/InstallVersionsTimeline'
import { useInstall } from '@/hooks/use-install'
import { useInstallOverview } from '@/hooks/use-install-overview'
import { useOrg } from '@/hooks/use-org'
import { getAppBranch } from '@/lib'
import type { TAppBranchRun, TInstallOverviewCommit } from '@/types'
import { latestBranchConfig } from '@/utils/branch-utils'
import { InstallAppBranch } from './InstallAppBranch'

const runFromCommit = (
  commit?: TInstallOverviewCommit
): TAppBranchRun | undefined =>
  commit
    ? {
        id: commit.run_id,
        workflow_id: commit.workflow_id,
        app_config_id: commit.app_config_id,
        status: commit.run_status,
        head_sha: commit.sha,
        created_at: commit.created_at,
        vcs_connection_commit:
          commit.sha || commit.message || commit.author
            ? {
                sha: commit.sha,
                message: commit.message,
                author_name: commit.author,
              }
            : undefined,
      }
    : undefined

export const InstallAppBranchContainer = () => {
  const { org } = useOrg()
  const { install } = useInstall()
  const { data: overview, isLoading: overviewLoading } = useInstallOverview()
  const branchId = install?.app_branch?.id

  const { data: branch, isLoading: branchLoading } = useQuery({
    queryKey: [
      'install-configuration-app-branch',
      org?.id,
      install?.app_id,
      branchId,
    ],
    queryFn: () =>
      getAppBranch({
        orgId: org!.id,
        appId: install!.app_id!,
        branchId: branchId!,
        latestConfig: true,
      }),
    enabled: !!org?.id && !!install?.app_id && !!branchId,
  })

  const desiredRunSource =
    overview?.branch_tracking?.desired_run ??
    overview?.branch_tracking?.selected_commit
  const desiredRun = runFromCommit(desiredRunSource)
  const appliedRunSource =
    overview?.branch_tracking?.applied_run ??
    overview?.branch_tracking?.applied_commit
  const appliedRun = runFromCommit(appliedRunSource)
  const branchConfig = branch ? latestBranchConfig(branch) : undefined
  const branchHref =
    org?.id && install?.app_id && branchId
      ? `/${org.id}/apps/${install.app_id}/branches/${branchId}`
      : undefined

  return (
    <InstallAppBranch
      appliedConfigId={install?.app_config_ref?.applied_config_id}
      desiredConfigId={install?.app_config_id}
      branchName={install?.app_branch?.name}
      branchHref={branchHref}
      branchConfig={branchConfig}
      desiredRun={desiredRun}
      desiredRunHref={branchRunHref({
        orgId: org?.id,
        appId: install?.app_id,
        commit: desiredRunSource,
      })}
      appliedRun={appliedRun}
      appliedRunHref={branchRunHref({
        orgId: org?.id,
        appId: install?.app_id,
        commit: appliedRunSource,
      })}
      isLoading={branchLoading || overviewLoading}
      history={<InstallVersionsTimeline />}
    />
  )
}

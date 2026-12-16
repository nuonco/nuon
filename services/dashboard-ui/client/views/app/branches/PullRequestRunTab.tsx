import { Navigate, useNavigate, useParams } from 'react-router'
import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { BackLink } from '@/components/common/BackLink'
import { DetailHeader } from '@/components/layout/DetailHeader'
import { DetailPage } from '@/components/layout/DetailPage'
import { ProviderError } from '@/components/layout/ProviderError'
import { Breadcrumbs } from '@/components/navigation/Breadcrumb'
import { PageTitle } from '@/components/navigation/PageTitle'
import { CancelWorkflowButton } from '@/components/workflows/CancelWorkflow'
import { PullRequestInstallChanges } from '@/components/pull-requests/PullRequestInstallChanges'
import { PullRequestRunDetail } from '@/components/pull-requests/PullRequestRunDetail'
import { useApp } from '@/hooks/use-app'
import { useBranch } from '@/hooks/use-branch'
import { useOrg } from '@/hooks/use-org'
import { usePRPreviewUI } from '@/hooks/use-pr-preview-ui'
import { getBranchWorkflowRun, getPreviewSources } from '@/lib'
import { latestBranchConfig } from '@/utils/branch-utils'
import type { TAPIError } from '@/types'

export const PullRequestRunTab = () => {
  const enabled = usePRPreviewUI()
  const { org } = useOrg()
  const { app } = useApp()
  const { branch } = useBranch()
  const navigate = useNavigate()
  const params = useParams()
  const orgId = org?.id ?? ''
  const appId = app?.id ?? ''
  const branchId = params.branchId ?? ''
  const prNumber = params.number
  const runId = params.previewRunId ?? ''
  const basePath = `/${orgId}/apps/${appId}/branches/${branchId}`
  const pullRequestPath = `${basePath}/pull-requests/${prNumber}`
  const currentConfig = latestBranchConfig(branch)
  const vcs =
    currentConfig?.connected_github_vcs_config ??
    currentConfig?.public_git_vcs_config

  const sources = useQuery({
    queryKey: ['preview-sources', orgId, appId, branchId],
    queryFn: () => getPreviewSources({ orgId, appId, branchId }),
    enabled: enabled && !!orgId && !!appId && !!branchId,
  })

  const {
    data: workflow,
    isPending,
    error,
  } = useQuery({
    placeholderData: keepPreviousData,
    queryKey: ['branch-run', orgId, appId, branchId, runId],
    queryFn: () => getBranchWorkflowRun({ orgId, appId, branchId, runId }),
    enabled: enabled && !!orgId && !!appId && !!branchId && !!runId,
    refetchInterval: 5000,
  })

  if (org && !enabled) {
    return (
      <>
        <PageTitle segments={['Preview run', app?.name]} />
        <Navigate to={`${basePath}`} replace />
      </>
    )
  }

  const source = sources.data?.pull_requests?.find(
    (pullRequest) => String(pullRequest.pr_number) === prNumber
  )
  const title = prNumber ? `#${prNumber}` : 'Pull request'

  return (
    <>
      <PageTitle segments={['Preview run', title]} />
      <Breadcrumbs
        breadcrumbs={[
          { path: `/${orgId}`, text: org?.name },
          { path: `/${orgId}/apps`, text: 'Apps' },
          { path: `/${orgId}/apps/${appId}`, text: app?.name },
          { path: basePath, text: branch?.name },
          { path: `${basePath}/pull-requests`, text: 'Pull requests' },
          { path: pullRequestPath, text: title },
          { path: `${pullRequestPath}/runs/${runId}`, text: 'Run' },
        ]}
      />
      {error && !workflow ? (
        <ProviderError error={error as TAPIError} />
      ) : (
        <DetailPage
          className="flex-1"
          header={
            <>
              <BackLink onClick={() => navigate(pullRequestPath)} />
              <DetailHeader
                backLink={false}
                title="Preview run"
                loading={isPending}
                loadingWidth={140}
                actions={
                  workflow ? <CancelWorkflowButton workflow={workflow} /> : null
                }
              />
            </>
          }
        >
          <PullRequestRunDetail
            workflow={workflow}
            headSha={source?.head_sha}
            repo={vcs?.repo}
            baseRef={vcs?.branch}
            orgId={orgId}
            appId={appId}
            isLoading={isPending}
            changes={
              <PullRequestInstallChanges
                workflow={workflow}
                branchId={branchId}
              />
            }
          />
        </DetailPage>
      )}
    </>
  )
}

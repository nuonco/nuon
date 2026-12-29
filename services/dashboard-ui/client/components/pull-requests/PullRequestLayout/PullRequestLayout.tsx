import type { ReactNode } from 'react'
import { Text } from '@/components/common/Text'
import { DetailPage } from '@/components/layout/DetailPage'
import { PageSection } from '@/components/layout/PageSection'
import { ProviderError } from '@/components/layout/ProviderError'
import { Breadcrumbs } from '@/components/navigation/Breadcrumb'
import { PageTitle } from '@/components/navigation/PageTitle'
import type { TAPIError, TInstallWorkflow, TPreviewSourcePR } from '@/types'
import type { TPreviewRunCounts } from '../preview-run-state'
import { PullRequestHeader } from '../PullRequestHeader'
import { PullRequestOverview } from '../PullRequestOverview'

export interface IPullRequestLayout {
  title: string
  appName?: string
  orgName?: string
  orgId: string
  appId: string
  branchName?: string
  basePath: string
  pullRequestPath: string
  prNumberLabel?: string
  sourcesError?: TAPIError | null
  hasSourcesData: boolean
  sourceMissing: boolean
  source?: TPreviewSourcePR
  repo?: string
  baseRef?: string
  counts: TPreviewRunCounts
  needsInput: boolean
  rerunDisabledReason?: string
  sourcesPending: boolean
  runsPending: boolean
  previewWorkflows: TInstallWorkflow[]
  backLink: ReactNode
  changes: ReactNode
  onEditConfig: () => void
  onRerun: () => void
  onViewHistory: () => void
}

export const PullRequestLayout = ({
  title,
  appName,
  orgName,
  orgId,
  appId,
  branchName,
  basePath,
  pullRequestPath,
  prNumberLabel,
  sourcesError,
  hasSourcesData,
  sourceMissing,
  source,
  repo,
  baseRef,
  counts,
  needsInput,
  rerunDisabledReason,
  sourcesPending,
  runsPending,
  previewWorkflows,
  backLink,
  changes,
  onEditConfig,
  onRerun,
  onViewHistory,
}: IPullRequestLayout) => {
  if (sourcesError && !hasSourcesData) {
    return (
      <PageSection>
        <PageTitle segments={[title, appName]} />
        {backLink}
        <ProviderError error={sourcesError} />
      </PageSection>
    )
  }

  if (sourceMissing) {
    return (
      <PageSection>
        <PageTitle segments={[title, appName]} />
        {backLink}
        <Text variant="body" theme="neutral">
          Pull request #{prNumberLabel} is not open against this branch.
        </Text>
      </PageSection>
    )
  }

  return (
    <>
      <PageTitle segments={[title, appName]} />
      <Breadcrumbs
        breadcrumbs={[
          { path: `/${orgId}`, text: orgName },
          { path: `/${orgId}/apps`, text: 'Apps' },
          { path: `/${orgId}/apps/${appId}`, text: appName },
          { path: basePath, text: branchName },
          { path: `${basePath}/pull-requests`, text: 'Pull requests' },
          { path: pullRequestPath, text: title },
        ]}
      />
      <DetailPage
        className="flex-1"
        header={
          <PullRequestHeader
            source={source}
            repo={repo}
            baseRef={baseRef}
            backLink={backLink}
            counts={counts}
            needsInput={needsInput}
            rerunDisabledReason={rerunDisabledReason}
            isLoading={sourcesPending}
            onEditConfig={onEditConfig}
            onRerun={onRerun}
            onViewHistory={onViewHistory}
          />
        }
      >
        <PullRequestOverview
          source={source}
          workflows={previewWorkflows}
          repo={repo}
          baseRef={baseRef}
          pullRequestPath={pullRequestPath}
          orgId={orgId}
          appId={appId}
          isLoading={runsPending}
          needsInput={needsInput}
          onEditConfig={onEditConfig}
          changes={changes}
        />
      </DetailPage>
    </>
  )
}

import type { ReactNode } from 'react'
import { CompositeError } from '@/components/common/CompositeError'
import { Text } from '@/components/common/Text'
import { OverviewLoadingTrack } from '@/components/branches/BranchOverview/OverviewLoadingTrack'
import { buildComponentsStep } from '@/components/branches/BranchOverview/overview-loading'
import {
  PreviewRunProgress,
  type TPreviewRunBuild,
} from '@/components/pull-requests/PreviewRunProgress'
import type { TInstallWorkflow } from '@/types'
import { previewRunInfo } from '../preview-run-info'
import { previewRunState } from '../preview-run-state'
import { PreviewRunSummary } from '../PreviewRunSummary'

export interface IPullRequestRunDetail {
  workflow?: TInstallWorkflow
  headSha?: string
  repo?: string
  baseRef?: string
  orgId?: string
  appId?: string
  changes?: ReactNode
  isLoading?: boolean
}

export const PullRequestRunDetail = ({
  workflow,
  headSha,
  repo,
  baseRef,
  orgId,
  appId,
  changes,
  isLoading = false,
}: IPullRequestRunDetail) => {
  const { sha, install, stages, failure, steps } = previewRunInfo(workflow)
  const state = workflow ? previewRunState(workflow) : undefined
  const running = state === 'running' && !failure
  const queued = state === 'queued'
  const diffReady =
    stages.find((stage) => stage.id === 'build-components')?.status ===
    'success'
  const buildMetadata = buildComponentsStep(steps)?.status?.metadata as
    | { builds?: TPreviewRunBuild[]; sandbox_build_id?: string }
    | undefined

  if (!isLoading && !workflow) {
    return (
      <Text variant="body" theme="neutral">
        This run could not be found.
      </Text>
    )
  }

  return (
    <div className="flex flex-col gap-6">
      <div className="flex flex-col gap-4">
        <PreviewRunSummary
          workflow={workflow}
          headSha={headSha}
          repo={repo}
          isLoading={isLoading}
        />

        {queued ? (
          <Text variant="subtext" theme="neutral">
            Waiting to start. Progress shows here once the run begins.
          </Text>
        ) : isLoading ? (
          <Text variant="subtext" theme="neutral" loading loadingWidth={220}>
            Preview progress
          </Text>
        ) : stages.length > 0 ? (
          <OverviewLoadingTrack stages={stages} label="Preview progress" />
        ) : null}

        {failure ? <CompositeError error={failure} /> : null}

        {running && diffReady ? (
          <PreviewRunProgress
            variant="inline"
            stages={stages}
            description={workflow?.status?.status_human_description}
            sha={sha}
            baseRef={baseRef}
            install={install}
          />
        ) : null}
      </div>

      {running && !diffReady ? (
        <div className="flex flex-1 flex-col items-center justify-center py-12">
          <PreviewRunProgress
            stages={stages}
            description={workflow?.status?.status_human_description}
            builds={buildMetadata?.builds}
            sandboxBuildId={buildMetadata?.sandbox_build_id}
            sha={sha}
            baseRef={baseRef}
            install={install}
            orgId={orgId}
            appId={appId}
          />
        </div>
      ) : null}

      {!running || diffReady ? changes : null}
    </div>
  )
}

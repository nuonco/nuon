import type { ReactNode } from 'react'
import { Button } from '@/components/common/Button'
import { CompositeError } from '@/components/common/CompositeError'
import { EmptyState } from '@/components/common/EmptyState'
import { Link } from '@/components/common/Link'
import { Text } from '@/components/common/Text'
import { SectionHeader } from '@/components/layout/SectionHeader'
import { OverviewLoadingTrack } from '@/components/branches/BranchOverview/OverviewLoadingTrack'
import { buildComponentsStep } from '@/components/branches/BranchOverview/overview-loading'
import {
  PreviewRunProgress,
  type TPreviewRunBuild,
} from '@/components/pull-requests/PreviewRunProgress'
import type { TInstallWorkflow, TPreviewSourcePR } from '@/types'
import { previewRunInfo } from '../preview-run-info'
import {
  isActivePreviewRun,
  isOutdatedPreviewRun,
  previewRunState,
} from '../preview-run-state'
import { PreviewRunSummary } from '../PreviewRunSummary'

export interface IPullRequestOverview {
  source?: TPreviewSourcePR
  workflows?: TInstallWorkflow[]
  repo?: string
  baseRef?: string
  pullRequestPath: string
  orgId?: string
  appId?: string
  changes?: ReactNode
  isLoading?: boolean
  needsInput?: boolean
  onEditConfig?: () => void
}

export const PullRequestOverview = ({
  source,
  workflows = [],
  repo,
  baseRef,
  pullRequestPath,
  orgId,
  appId,
  changes,
  isLoading = false,
  needsInput = false,
  onEditConfig,
}: IPullRequestOverview) => {
  const latest = workflows[0]
  const { sha, install, stages, failure, steps } = previewRunInfo(latest)
  const state = latest ? previewRunState(latest) : undefined
  const outdated = !!latest && isOutdatedPreviewRun(latest, source?.head_sha)
  const running = state === 'running' && !failure
  const queued = state === 'queued'
  const otherActive = workflows.filter(
    (workflow) => workflow.id !== latest?.id && isActivePreviewRun(workflow)
  )
  const diffReady =
    stages.find((stage) => stage.id === 'build-components')?.status ===
    'success'
  const buildMetadata = buildComponentsStep(steps)?.status?.metadata as
    | { builds?: TPreviewRunBuild[]; sandbox_build_id?: string }
    | undefined

  return (
    <div className="flex flex-1 flex-col gap-6">
      {isLoading || latest ? (
        <div className="flex flex-col gap-4">
          <SectionHeader
            title="Latest preview"
            description={
              outdated
                ? 'This run is for an older commit than the pull request.'
                : undefined
            }
            actions={
              latest?.id ? (
                <Link href={`${pullRequestPath}/runs/${latest.id}`}>
                  View run
                </Link>
              ) : undefined
            }
          />

          <PreviewRunSummary
            workflow={latest}
            headSha={source?.head_sha}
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
          ) : (
            <OverviewLoadingTrack stages={stages} label="Preview progress" />
          )}

          {failure ? <CompositeError error={failure} /> : null}

          {otherActive.length > 0 ? (
            <Text variant="subtext" theme="neutral">
              {otherActive.length === 1
                ? '1 other run is'
                : `${otherActive.length} other runs are`}{' '}
              still in progress for this pull request. Open Preview history to
              see them.
            </Text>
          ) : null}

          {running && diffReady ? (
            <PreviewRunProgress
              variant="inline"
              stages={stages}
              description={latest?.status?.status_human_description}
              sha={sha}
              baseRef={baseRef}
              install={install}
            />
          ) : null}
        </div>
      ) : (
        <div className="flex flex-1 flex-col items-center justify-center">
          <EmptyState
            variant="history"
            emptyTitle="No preview runs yet"
            emptyMessage="A run starts when this pull request is opened or pushed to."
            action={
              needsInput ? (
                <Button variant="secondary" onClick={onEditConfig}>
                  Choose an install
                </Button>
              ) : undefined
            }
          />
        </div>
      )}

      {running && !diffReady ? (
        <div className="flex flex-1 flex-col items-center justify-center py-12">
          <PreviewRunProgress
            stages={stages}
            description={latest?.status?.status_human_description}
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

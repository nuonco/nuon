import { Badge } from '@/components/common/Badge'
import { CommitLink } from '@/components/common/GitReferenceLink'
import { Duration } from '@/components/common/Duration'
import { LabeledStatus } from '@/components/common/LabeledStatus'
import { LabeledValue } from '@/components/common/LabeledValue'
import { Text } from '@/components/common/Text'
import { Time } from '@/components/common/Time'
import { previewModeDisplayLabel } from '@/components/branches/shared/preview-mode'
import type { TInstallWorkflow } from '@/types'
import { previewRunInfo } from '../preview-run-info'
import { isOutdatedPreviewRun, previewRunState } from '../preview-run-state'

export interface IPreviewRunSummary {
  workflow?: TInstallWorkflow
  headSha?: string
  repo?: string
  isLoading?: boolean
}

export const PreviewRunSummary = ({
  workflow,
  headSha,
  repo,
  isLoading = false,
}: IPreviewRunSummary) => {
  const { run, mode, sha, install, oneOff } = previewRunInfo(workflow)
  const state = workflow ? previewRunState(workflow) : undefined
  const outdated = !!workflow && isOutdatedPreviewRun(workflow, headSha)
  const noInstall = mode === 'build-only' || mode === 'none'
  const started =
    state === 'queued' ? undefined : workflow?.started_at || workflow?.created_at

  return (
    <div className="flex flex-wrap gap-x-10 gap-y-4">
      <LabeledStatus
        label="Status"
        loading={isLoading}
        loadingWidth={80}
        statusProps={
          workflow
            ? {
                status:
                  state === 'queued'
                    ? 'queued'
                    : workflow.status?.status || run?.status || 'pending',
              }
            : undefined
        }
        tooltipProps={{
          tipContent: workflow?.status?.status_human_description,
          position: 'bottom',
        }}
      />
      <LabeledValue label="Commit" loading={isLoading} loadingWidth={70}>
        <span className="flex items-center gap-2">
          {sha ? <CommitLink sha={sha} repo={repo} /> : <Text>—</Text>}
          {outdated ? (
            <Badge size="sm" theme="warn">
              Outdated
            </Badge>
          ) : null}
        </span>
      </LabeledValue>
      <LabeledValue label="Mode" loading={isLoading} loadingWidth={70}>
        {previewModeDisplayLabel(mode ?? 'plan-only')}
      </LabeledValue>
      {noInstall ? null : (
        <LabeledValue label="Install" loading={isLoading} loadingWidth={70}>
          {install || 'None selected'}
        </LabeledValue>
      )}
      <LabeledValue label="Settings" loading={isLoading} loadingWidth={90}>
        {oneOff ? 'One-off for this run' : 'Branch default'}
      </LabeledValue>
      <LabeledValue label="Started" loading={isLoading} loadingWidth={60}>
        {started ? (
          <Time time={started} format="relative" variant="subtext" />
        ) : (
          <Text variant="subtext" theme="neutral">
            Not started
          </Text>
        )}
      </LabeledValue>
      {workflow?.finished && workflow.execution_time ? (
        <LabeledValue label="Duration">
          <Duration nanoseconds={workflow.execution_time} variant="subtext" />
        </LabeledValue>
      ) : null}
    </div>
  )
}

import { Badge } from '@/components/common/Badge'
import { EmptyState } from '@/components/common/EmptyState'
import { Text } from '@/components/common/Text'
import { Timeline } from '@/components/common/Timeline'
import { TimelineEvent } from '@/components/common/TimelineEvent'
import { TimelineSkeleton } from '@/components/common/TimelineSkeleton'
import {
  InstallVersionDetails,
  installVersionSource,
  resolveInstallVersionStatus,
} from '@/components/install-versions/InstallVersionDetails'
import { panelTriggerClass } from '@/components/surfaces/panel-trigger'
import type { TInstallAppConfigVersion } from '@/types'

const LIMIT = 10

export interface IInstallVersionsTimeline {
  versions: TInstallAppConfigVersion[]
  isLoading?: boolean
  orgId?: string
  installId?: string
  appId?: string
}

export const InstallVersionsTimeline = ({
  versions,
  isLoading,
  orgId,
  installId,
  appId,
}: IInstallVersionsTimeline) => {
  if (isLoading) return <TimelineSkeleton eventCount={5} />

  if (!versions?.length) {
    return (
      <EmptyState
        variant="table"
        emptyTitle="No runs applied yet"
        emptyMessage="Branch runs appear here once applied to this install."
      />
    )
  }

  return (
    <Timeline<TInstallAppConfigVersion>
      events={versions}
      eventCount={LIMIT}
      getEventKey={(version) => version.id}
      pagination={{ hasNext: false, offset: 0, limit: LIMIT }}
      renderEvent={(version) => {
        const branchRun = version?.app_branch_run
        const isBranchRun = !!branchRun || !!version?.app_branch_run_id
        const commit = branchRun?.vcs_connection_commit
        const subject = commit?.message?.trim()?.split('\n')[0]?.trim()
        const sha = commit?.sha ?? branchRun?.head_sha
        const title =
          subject ||
          (isBranchRun && sha ? sha.slice(0, 7) : undefined) ||
          (isBranchRun ? 'Branch run' : 'Config sync')

        return (
          <TimelineEvent
            createdAt={version?.created_at}
            status={resolveInstallVersionStatus(version)}
            badge={{ children: installVersionSource(version), theme: 'neutral' }}
            title={
              <InstallVersionDetails
                version={version}
                orgId={orgId}
                installId={installId}
                appId={appId}
                panelKey={`install-version-${version?.id}`}
                triggerButton={{
                  variant: 'ghost',
                  className: panelTriggerClass,
                  children: title,
                }}
              />
            }
            additionalCaption={
              commit || branchRun?.app_branch?.name ? (
                <span className="flex items-center gap-2">
                  {branchRun?.app_branch?.name ? (
                    <Badge size="sm" theme="info">
                      {branchRun.app_branch.name}
                    </Badge>
                  ) : null}
                  {commit?.author_name ? (
                    <Text variant="subtext" theme="neutral">
                      {commit.author_name}
                    </Text>
                  ) : null}
                  {branchRun?.pr_number ? (
                    <Badge size="sm" theme="neutral">
                      PR #{branchRun.pr_number}
                    </Badge>
                  ) : null}
                </span>
              ) : null
            }
          />
        )
      }}
    />
  )
}

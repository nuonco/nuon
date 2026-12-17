import { RunSourceMark } from '@/components/branches/BranchOverview/RunSourceCard'
import { resolveRunSource } from '@/components/branches/BranchOverview/run-source'
import { useCommitSubject } from '@/components/branches/shared/use-commit-subject'
import { CommitLink } from '@/components/common/GitReferenceLink'
import { Link } from '@/components/common/Link'
import { Text } from '@/components/common/Text'
import { Time } from '@/components/common/Time'
import { Tooltip } from '@/components/common/Tooltip'
import type { TInstallResourceSyncStatusOrigin } from '@/types'
import { humanize } from '@/utils/string-utils'

export const RunRef = ({
  href,
  origin,
  repo,
}: {
  href?: string
  origin: TInstallResourceSyncStatusOrigin
  repo?: string
}) => {
  const run = origin.run
  const source = run
    ? resolveRunSource({ metadata: run.metadata }, repo)
    : undefined
  const { subject, fullMessage, showTooltip } = useCommitSubject(run?.message)
  const label = run
    ? subject || 'View run'
    : humanize(origin.workflow_type ?? '')

  const labelNode = href ? (
    <Link href={href} className="block max-w-full truncate min-w-0">
      {label}
    </Link>
  ) : (
    <Text
      as="span"
      variant="subtext"
      nowrap
      className="block max-w-full truncate min-w-0"
    >
      {label}
    </Text>
  )

  return (
    <span className="flex items-center gap-1.5 min-w-0 max-w-full" data-testid="run-ref">
      {source?.kind === 'pull-request' || source?.kind === 'tag' ? (
        <RunSourceMark source={source} />
      ) : run && !subject ? (
        <CommitLink sha={run.sha} repo={repo} className="shrink-0" />
      ) : null}
      {showTooltip ? (
        <Tooltip
          position="top"
          className="inline-flex min-w-0 max-w-full items-center"
          tipContentClassName="whitespace-normal max-w-80"
          tipContent={
            <Text
              variant="subtext"
              className="!line-clamp-4 break-words whitespace-pre-line"
            >
              {fullMessage}
            </Text>
          }
        >
          {labelNode}
        </Tooltip>
      ) : (
        labelNode
      )}
      {run?.author ? (
        <Text
          as="span"
          variant="subtext"
          theme="neutral"
          className="shrink-0 whitespace-nowrap"
        >
          · {run.author}
        </Text>
      ) : null}
    </span>
  )
}

export interface ILiveBuild {
  appliedAt?: string
  deployHref?: string
  origin?: TInstallResourceSyncStatusOrigin
  originHref?: string
  variant?: 'deploy' | 'sync'
}

export const LiveBuild = ({
  appliedAt,
  deployHref,
  origin,
  originHref,
  variant = 'deploy',
}: ILiveBuild) => (
  <div
    className="flex min-w-0 flex-wrap items-center gap-x-1.5 gap-y-1"
    data-testid="live-build"
  >
    <Text as="span" variant="subtext" theme="neutral">
      {variant === 'sync' ? 'Synced' : 'Deployed'}
    </Text>
    {origin ? <RunRef origin={origin} href={originHref} /> : null}
    {appliedAt ? (
      <Text as="span" variant="subtext" theme="neutral" flex nowrap>
        {origin ? '·' : null}
        <Time
          time={appliedAt}
          format="relative"
          variant="subtext"
          theme="neutral"
        />
      </Text>
    ) : null}
    {deployHref ? (
      <Link href={deployHref} className="ml-1.5">
        {variant === 'sync' ? 'View sync' : 'View deployment'}
      </Link>
    ) : null}
  </div>
)

import {
  CommitLink,
  PullRequestLink,
  TagLink,
} from '@/components/common/GitReferenceLink'
import { Link } from '@/components/common/Link'
import { Text } from '@/components/common/Text'
import { Time } from '@/components/common/Time'
import { Tooltip } from '@/components/common/Tooltip'
import { useCommitSubject } from '../shared/use-commit-subject'
import type { TGroupCurrentRun } from './group-current-run'

const SourceMark = ({ version }: { version: Exclude<TGroupCurrentRun, string> }) => {
  if (version.source.kind === 'pull-request') {
    return (
      <PullRequestLink
        number={version.source.number}
        href={version.source.url}
        textVariant="label"
        className="shrink-0"
      />
    )
  }
  if (version.source.kind === 'tag') {
    return (
      <TagLink
        tag={version.source.tag}
        href={version.source.url}
        textVariant="label"
        className="max-w-36 shrink-0 truncate"
      />
    )
  }
  return null
}

export const GroupCurrentRun = ({
  version,
  isLoading,
}: {
  version?: TGroupCurrentRun
  isLoading?: boolean
}) => {
  const { subject, fullMessage, showTooltip } = useCommitSubject(
    typeof version === 'object' ? version.message : undefined
  )
  if (isLoading) {
    return <Text variant="subtext" loading loadingWidth={16} />
  }
  if (!version || typeof version === 'string') {
    return (
      <Text variant="subtext" theme="neutral">
        {typeof version === 'string' ? version : 'None'}
      </Text>
    )
  }

  const hasSourceBadge =
    version.source.kind === 'pull-request' || version.source.kind === 'tag'
  const hasMeta = hasSourceBadge || !!version.author || !!version.createdAt
  const hasFallbackSource = hasSourceBadge || !!version.sha
  const fallbackRunText =
    version.source.kind === 'manual' ? 'Manual run' : hasFallbackSource ? 'View run' : 'Branch run'

  const metaLine = hasMeta ? (
    <span className="flex min-w-0 max-w-full items-center gap-1">
      {hasSourceBadge ? <SourceMark version={version} /> : null}
      {hasSourceBadge && (version.author || version.createdAt) ? (
        <Text variant="label" theme="neutral" className="shrink-0">
          ·
        </Text>
      ) : null}
      {version.author ? (
        <Text variant="label" theme="neutral" nowrap className="min-w-0 truncate">
          {version.author}
        </Text>
      ) : null}
      {version.author && version.createdAt ? (
        <Text variant="label" theme="neutral" className="shrink-0">
          ·
        </Text>
      ) : null}
      {version.createdAt ? (
        <Time
          variant="label"
          theme="neutral"
          className="shrink-0 whitespace-nowrap"
          time={version.createdAt}
          format="relative"
        />
      ) : null}
    </span>
  ) : null

  const mark = subject ? (
    <span className="flex min-w-0 max-w-full flex-col gap-0.5">
      {version.runHref ? (
        <Link
          href={version.runHref}
          textVariant="subtext"
          className="block min-w-0 max-w-full truncate"
        >
          {subject}
        </Link>
      ) : (
        <Text
          variant="subtext"
          nowrap
          className="block min-w-0 max-w-full truncate"
        >
          {subject}
        </Text>
      )}
      {metaLine}
    </span>
  ) : (
    <span className="flex min-w-0 max-w-full flex-col gap-0.5">
      <span className="flex min-w-0 max-w-full items-center gap-1.5">
        {version.sha && !hasSourceBadge ? (
          <CommitLink
            sha={version.sha}
            href={version.shaUrl}
            textVariant="subtext"
            className="shrink-0"
          />
        ) : null}
        {version.runHref ? (
          <Link
            href={version.runHref}
            textVariant="subtext"
            className="block min-w-0 max-w-full truncate"
          >
            {fallbackRunText}
          </Link>
        ) : !version.sha ? (
          <Text variant="subtext" theme="neutral" nowrap className="min-w-0 truncate">
            {fallbackRunText}
          </Text>
        ) : null}
      </span>
      {metaLine}
    </span>
  )

  if (!showTooltip) return mark

  return (
    <Tooltip
      position="top"
      className="block min-w-0 max-w-full"
      tipContentClassName="whitespace-normal max-w-80"
      tipContent={
        <span className="flex flex-col gap-1">
          <Text
            variant="subtext"
            className="!line-clamp-4 break-words whitespace-pre-line"
          >
            {fullMessage}
          </Text>
          {version.author || version.createdAt ? (
            <span className="flex flex-wrap items-center gap-x-1.5 gap-y-0.5">
              {version.author ? (
                <Text variant="label" theme="neutral">
                  {version.author}
                </Text>
              ) : null}
              {version.author && version.createdAt ? (
                <Text variant="label" theme="neutral">
                  ·
                </Text>
              ) : null}
              {version.createdAt ? (
                <Time
                  variant="label"
                  theme="neutral"
                  time={version.createdAt}
                  format="relative"
                />
              ) : null}
            </span>
          ) : null}
        </span>
      }
    >
      {mark}
    </Tooltip>
  )
}

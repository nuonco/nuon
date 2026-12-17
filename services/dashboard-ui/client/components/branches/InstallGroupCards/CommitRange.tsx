import { Icon } from '@/components/common/Icon'
import { Text } from '@/components/common/Text'
import { Time } from '@/components/common/Time'
import { Tooltip } from '@/components/common/Tooltip'
import { useCommitSubject } from '../shared/use-commit-subject'

export interface ICommitRange {
  message?: string
  author?: string
  sha?: string
  previousSha?: string
  createdAt?: string
}

const shortSha = (sha?: string) => (sha ? sha.slice(0, 7) : undefined)

export const commitRangeLabel = (commit: ICommitRange) => {
  const next = shortSha(commit.sha)
  const previous = shortSha(commit.previousSha)
  if (!next) return previous
  if (!previous || previous === next || commit.previousSha === commit.sha) {
    return next
  }
  return `${previous} → ${next}`
}

export const CommitRange = ({ commit }: { commit: ICommitRange }) => {
  const { subject, fullMessage, showTooltip } = useCommitSubject(commit.message)
  const shaLabel = commitRangeLabel(commit)
  if (!subject && !shaLabel) return null

  if (subject) {
    const line = (
      <span className="flex min-w-0 max-w-full items-center gap-x-2">
        <Text
          variant="subtext"
          nowrap
          className="min-w-0 max-w-md truncate"
        >
          {subject}
        </Text>
        {commit.author ? (
          <Text variant="subtext" theme="neutral" className="shrink-0">
            · {commit.author}
          </Text>
        ) : null}
        {commit.createdAt ? (
          <Text
            variant="subtext"
            theme="neutral"
            flex
            className="shrink-0 items-center gap-1"
          >
            ·
            <Time
              variant="subtext"
              theme="neutral"
              time={commit.createdAt}
              format="relative"
            />
          </Text>
        ) : null}
      </span>
    )

    if (!showTooltip) return line

    return (
      <Tooltip
        position="top"
        className="inline-flex min-w-0 max-w-full items-center"
        tipContentClassName="whitespace-normal max-w-80"
        tipContent={
          <span className="flex flex-col gap-1">
            <Text
              variant="subtext"
              className="!line-clamp-4 break-words whitespace-pre-line"
            >
              {fullMessage}
            </Text>
            {commit.author || commit.createdAt ? (
              <span className="flex flex-wrap items-center gap-x-2 gap-y-1">
                {commit.author ? (
                  <Text variant="subtext" theme="neutral">
                    {commit.author}
                  </Text>
                ) : null}
                {commit.createdAt ? (
                  <Time
                    variant="subtext"
                    theme="neutral"
                    time={commit.createdAt}
                    format="relative"
                  />
                ) : null}
              </span>
            ) : null}
          </span>
        }
      >
        {line}
      </Tooltip>
    )
  }

  return (
    <Tooltip
      position="top"
      className="inline-flex items-center"
      tipContentClassName="whitespace-normal max-w-80"
      tipContent={
        <span className="flex flex-wrap items-center gap-x-2 gap-y-1">
          <Text variant="subtext" family="mono" theme="neutral">
            {shaLabel}
          </Text>
          {commit.author ? (
            <Text variant="subtext" theme="neutral">
              {commit.author}
            </Text>
          ) : null}
          {commit.createdAt ? (
            <Time
              variant="subtext"
              theme="neutral"
              time={commit.createdAt}
              format="relative"
            />
          ) : null}
        </span>
      }
    >
      <Text variant="subtext" theme="neutral" family="mono" flex>
        <Icon variant="GitCommitIcon" size="1em" />
        {shaLabel}
      </Text>
    </Tooltip>
  )
}

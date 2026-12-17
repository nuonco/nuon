import { Avatar } from '@/components/common/Avatar'
import { CommitLink } from '@/components/common/GitReferenceLink'
import { Link } from '@/components/common/Link'
import { Status } from '@/components/common/Status'
import { Text } from '@/components/common/Text'
import { Time } from '@/components/common/Time'
import { Tooltip } from '@/components/common/Tooltip'
import { cn } from '@/utils/classnames'
import { useCommitSubject } from '../shared/use-commit-subject'

export interface IBranchRunCommit {
  status?: string
  displayVariant?: 'inline' | 'stacked'
  href?: string
  isExternal?: boolean
  message?: string
  author?: string
  avatarUrl?: string
  sha?: string
  repo?: string
  createdAt?: string
  className?: string
  showStatus?: boolean
}

export const BranchRunCommit = ({
  status,
  displayVariant = 'stacked',
  href,
  isExternal,
  message,
  author,
  avatarUrl,
  sha,
  repo,
  createdAt,
  className,
  showStatus = true,
}: IBranchRunCommit) => {
  const { subject, fullMessage, showTooltip } = useCommitSubject(message)
  const showSha = !!sha && !subject
  const hasMeta = !!author || !!createdAt

  const wrapWithTooltip = (node: React.ReactNode, wrapperClass: string) =>
    showTooltip ? (
      <Tooltip
        position="top"
        className={wrapperClass}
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
        {node}
      </Tooltip>
    ) : (
      node
    )

  if (displayVariant === 'inline') {
    const labelText = subject || 'View run'
    const labelNode = href ? (
      <Link
        href={href}
        isExternal={isExternal}
        textVariant="subtext"
        className={
          isExternal
            ? 'max-w-full min-w-0'
            : 'block max-w-full truncate min-w-0'
        }
      >
        {labelText}
      </Link>
    ) : (
      <Text
        as="span"
        variant="subtext"
        nowrap
        className="block max-w-full truncate min-w-0"
      >
        {subject || 'Run in progress'}
      </Text>
    )

    return (
      <span className={cn('flex items-center gap-1.5 min-w-0', className)}>
        {showStatus ? (
          <Status
            status={status ?? 'pending'}
            isWithoutText
            className="shrink-0"
          />
        ) : null}
        {avatarUrl ? (
          <Avatar
            src={avatarUrl}
            alt={author ?? ''}
            size="xs"
            shape="circle"
            className="shrink-0"
          />
        ) : null}
        {showSha ? (
          <CommitLink
            sha={sha}
            repo={repo}
            showIcon={false}
            className="shrink-0"
          />
        ) : null}
        {wrapWithTooltip(labelNode, 'inline-flex min-w-0 max-w-full')}
        {createdAt ? (
          <Time
            as="span"
            variant="subtext"
            theme="neutral"
            className="shrink-0 whitespace-nowrap"
            time={createdAt}
            format="relative"
          />
        ) : null}
      </span>
    )
  }

  const stackedLabelText = subject || 'View run'
  const stackedLabelNode = href ? (
    <Link
      href={href}
      isExternal={isExternal}
      variant="inline"
      className={
        isExternal ? 'max-w-full min-w-0' : 'block truncate !w-full'
      }
    >
      {stackedLabelText}
    </Link>
  ) : (
    <span className="block truncate text-cool-grey-950 dark:text-white">
      {subject || 'Run in progress'}
    </span>
  )

  return (
    <div className={cn('flex flex-col gap-1 min-w-0', className)}>
      <div className="flex items-center gap-2 min-w-0">
        {showStatus ? (
          <Status
            status={status ?? 'pending'}
            isWithoutText
            className="shrink-0"
          />
        ) : null}
        {showSha ? (
          <CommitLink
            sha={sha}
            repo={repo}
            showIcon={false}
            className="shrink-0"
          />
        ) : null}
        <div className="min-w-0 flex-1 text-[13px] leading-5">
          {wrapWithTooltip(stackedLabelNode, 'block min-w-0 max-w-full')}
        </div>
      </div>

      {hasMeta ? (
        <div className="flex items-center gap-1.5 min-w-0">
          {avatarUrl ? (
            <Avatar
              src={avatarUrl}
              alt={author ?? ''}
              size="xs"
              shape="circle"
              className="shrink-0"
            />
          ) : null}
          {author ? (
            <Text
              variant="subtext"
              theme="neutral"
              nowrap
              className="truncate min-w-0"
            >
              {author}
            </Text>
          ) : null}
          {author && createdAt ? (
            <Text variant="subtext" theme="neutral" className="shrink-0">
              ·
            </Text>
          ) : null}
          {createdAt ? (
            <Time
              variant="subtext"
              theme="neutral"
              className="shrink-0"
              time={createdAt}
              format="relative"
            />
          ) : null}
        </div>
      ) : null}
    </div>
  )
}

import type { TPrLink } from '@/components/branches/shared/pr-link'
import { Avatar } from '@/components/common/Avatar'
import { Badge } from '@/components/common/Badge'
import { Expand } from '@/components/common/Expand'
import {
  CommitLink,
  PullRequestLink,
  TagLink,
} from '@/components/common/GitReferenceLink'
import { Icon } from '@/components/common/Icon'
import { Link } from '@/components/common/Link'
import { ShowMore } from '@/components/common/ShowMore'
import { Status } from '@/components/common/Status'
import { Text } from '@/components/common/Text'
import { Time } from '@/components/common/Time'
import type { TRunSource } from './run-source'

export interface IRunCommit {
  message?: string
  author?: string
  avatarUrl?: string
  sha?: string
  shaUrl?: string
  createdAt?: string
  committedAt?: string
  pullRequest?: TPrLink | null
}

export interface IRunBaseline {
  sha?: string
  shaUrl?: string
  runHref?: string
}

export interface IRunSourceCard {
  source: TRunSource
  title: string
  sha?: string
  shaUrl?: string
  author?: string
  status?: string
  commit?: IRunCommit
  previewMode?: string
  baseline?: IRunBaseline
  runAt?: string
}

const Age = ({ label, time }: { label: string; time?: string }) =>
  time ? (
    <span className="inline-flex items-center gap-1">
      <Text as="span" variant="subtext" theme="neutral">
        {label}
      </Text>
      <Time
        as="span"
        variant="subtext"
        theme="neutral"
        time={time}
        format="relative"
      />
    </span>
  ) : null

const TRIGGER_LABEL: Record<TRunSource['kind'], string> = {
  'pull-request': 'Pull request',
  tag: 'Tag',
  manual: 'Manual run',
  commit: 'Push',
}

const SourceIdentity = ({ source }: { source: TRunSource }) => {
  if (source.kind === 'pull-request') {
    return (
      <span className="flex flex-wrap items-center gap-2">
        <PullRequestLink
          number={source.number}
          href={source.url}
          label={`Pull request #${source.number}`}
          textVariant="body"
          weight="strong"
        />
        {source.baseBranch ? (
          <Text variant="subtext" theme="neutral">
            into{' '}
            <Text as="span" variant="subtext" family="mono">
              {source.baseBranch}
            </Text>
          </Text>
        ) : null}
        {source.label ? (
          <Badge size="sm" theme="neutral">
            <Icon variant="TagIcon" size={12} />
            {source.label}
          </Badge>
        ) : null}
      </span>
    )
  }

  if (source.kind === 'tag') {
    return (
      <TagLink
        tag={source.tag}
        href={source.url}
        textVariant="body"
        weight="strong"
      />
    )
  }

  return null
}

export const RunSourceMark = ({ source }: { source: TRunSource }) => {
  if (source.kind === 'tag') {
    return <TagLink tag={source.tag} href={source.url} textVariant="subtext" />
  }

  if (source.kind === 'pull-request') {
    return (
      <span className="flex flex-wrap items-center gap-2">
        <PullRequestLink
          number={source.number}
          href={source.url}
          textVariant="subtext"
        />
        {source.label ? (
          <Badge size="sm" theme="neutral">
            <Icon variant="TagIcon" size={12} />
            {source.label}
          </Badge>
        ) : null}
      </span>
    )
  }

  return null
}

const TRAILING_PR = /\s*\(#(\d+)\)\s*$/

const CommitSubject = ({
  subject,
  pullRequest,
}: {
  subject: string
  pullRequest?: TPrLink | null
}) => {
  const match = subject.match(TRAILING_PR)
  const linked =
    pullRequest && match && Number(match[1]) === pullRequest.number
      ? pullRequest
      : undefined
  const text = linked && match ? subject.slice(0, match.index) : subject

  return (
    <Text variant="body" weight="strong" className="break-words">
      {text}
      {linked ? (
        <>
          {' ('}
          <PullRequestLink
            number={linked.number}
            href={linked.url}
            label={`#${linked.number}`}
            showIcon={false}
            textVariant="body"
            variant="inline"
            weight="strong"
          />
          {')'}
        </>
      ) : null}
    </Text>
  )
}

export const RunCommitSummary = ({
  source,
  title,
  author,
  commit,
  previewMode,
  runAt,
}: IRunSourceCard) => {
  const commitAuthor = commit?.author ?? author
  const message = commit?.message || title
  const [subject, ...rest] = message.split('\n')
  const description = rest.join('\n').trim()
  const subjectNode = (
    <CommitSubject subject={subject} pullRequest={commit?.pullRequest} />
  )

  return (
    <div className="flex min-w-0 flex-1 flex-col gap-2">
      <SourceIdentity source={source} />
      {description ? (
        <Expand
          id={`run-commit-message-${commit?.sha ?? subject}`}
          interactiveHeading
          isIconBeforeHeading
          toggleLabel="Show commit message"
          headerClassName="!p-0 !items-center"
          heading={subjectNode}
        >
          <Text
            as="p"
            variant="subtext"
            className="break-words whitespace-pre-line pt-1 pl-10"
          >
            {description}
          </Text>
        </Expand>
      ) : (
        subjectNode
      )}
      <span className="flex flex-wrap items-center gap-x-2 gap-y-1">
        {commit?.avatarUrl ? (
          <Avatar
            src={commit.avatarUrl}
            alt={commitAuthor ?? ''}
            size="xs"
            shape="circle"
          />
        ) : null}
        {commitAuthor ? (
          <Text variant="subtext" theme="neutral">
            {commitAuthor}
          </Text>
        ) : null}
        <Age label="Commit was" time={commit?.committedAt} />
        <Age label="Branch run was" time={runAt} />
        <Text variant="subtext" theme="neutral">
          · {TRIGGER_LABEL[source.kind]}
        </Text>
        {previewMode ? (
          <Badge size="sm" theme="info">
            {previewMode}
          </Badge>
        ) : null}
      </span>
    </div>
  )
}

export const RunSourceCard = ({
  source,
  title,
  sha,
  shaUrl,
  author,
  status,
  commit,
  previewMode,
  baseline,
  runAt,
}: IRunSourceCard) => {
  const commitSha = commit?.sha ?? sha
  const commitUrl = commit?.shaUrl ?? shaUrl
  const commitAuthor = commit?.author ?? author
  const message = commit?.message?.trim()
  const hasIdentity = source.kind === 'pull-request' || source.kind === 'tag'

  return (
    <section className="border rounded-xl bg-white dark:bg-dark-grey-900 shadow-sm overflow-hidden min-w-0">
      <header className="flex items-center justify-between gap-3 px-5 py-4">
        <Text variant="h3" weight="strong">
          Run information
        </Text>
        {status ? <Status status={status} /> : null}
      </header>
      <div className="flex flex-col gap-3 p-5 border-t">
        {hasIdentity ? <SourceIdentity source={source} /> : null}
        <ShowMore key={message || title}>
          <Text as="p" variant="subtext" className="break-words whitespace-pre-line">
            {message || title}
          </Text>
        </ShowMore>
        {(!message && commitSha) || commitAuthor || commit?.committedAt || runAt ? (
          <span className="flex flex-wrap items-center gap-x-2 gap-y-1">
            {!message && commitSha ? (
              <CommitLink sha={commitSha} href={commitUrl} />
            ) : null}
            {commit?.avatarUrl ? (
              <Avatar
                src={commit.avatarUrl}
                alt={commitAuthor ?? ''}
                size="xs"
                shape="circle"
              />
            ) : null}
            {commitAuthor ? (
              <Text variant="subtext" theme="neutral">
                {commitAuthor}
              </Text>
            ) : null}
            <Age label="Commit was" time={commit?.committedAt} />
            <Age label="Branch run was" time={runAt} />
          </span>
        ) : null}
        <span className="flex flex-wrap items-center gap-x-2 gap-y-1">
          <Text variant="label" theme="neutral">
            Triggered by
          </Text>
          <Text variant="subtext">{TRIGGER_LABEL[source.kind]}</Text>
          {previewMode ? (
            <Badge size="sm" theme="info">
              {previewMode}
            </Badge>
          ) : null}
        </span>
        {baseline ? (
          <span className="flex flex-wrap items-center gap-x-2 gap-y-1">
            <Text variant="label" theme="neutral">
              Comparing against
            </Text>
            {baseline.runHref ? (
              <Link href={baseline.runHref}>Previous run</Link>
            ) : baseline.sha ? (
              <CommitLink sha={baseline.sha} href={baseline.shaUrl} />
            ) : (
              <Text variant="subtext" theme="neutral">
                No previous run
              </Text>
            )}
          </span>
        ) : null}
      </div>
    </section>
  )
}

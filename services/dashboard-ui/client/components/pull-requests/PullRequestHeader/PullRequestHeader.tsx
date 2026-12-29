import type { CSSProperties, ReactNode } from 'react'
import { Badge } from '@/components/common/Badge'
import '@/components/common/LabelBadge.css'
import { Button } from '@/components/common/Button'
import { CommitLink } from '@/components/common/GitReferenceLink'
import { Icon } from '@/components/common/Icon'
import { Link } from '@/components/common/Link'
import { Menu } from '@/components/common/Menu'
import { SplitButton } from '@/components/common/SplitButton'
import { Text } from '@/components/common/Text'
import { Time } from '@/components/common/Time'
import { DetailHeader } from '@/components/layout/DetailHeader'
import type { TPreviewSourcePR } from '@/types'
import {
  previewRunCountsLabel,
  type TPreviewRunCounts,
} from '../preview-run-state'

const githubLabelColor = (color?: string) =>
  color && /^[0-9a-fA-F]{6}$/.test(color) ? `#${color}` : undefined

export interface IPullRequestHeader {
  source?: TPreviewSourcePR
  repo?: string
  baseRef?: string
  backLink?: ReactNode
  counts?: TPreviewRunCounts
  needsInput?: boolean
  rerunDisabledReason?: string
  isLoading?: boolean
  onEditConfig?: () => void
  onRerun?: () => void
  onViewHistory?: () => void
}

export const PullRequestHeader = ({
  source,
  repo,
  baseRef,
  backLink,
  counts,
  needsInput = false,
  rerunDisabledReason,
  isLoading = false,
  onEditConfig,
  onRerun,
  onViewHistory,
}: IPullRequestHeader) => {
  const inFlight = counts ? previewRunCountsLabel(counts) : ''

  const historyItem = (
    <Button isMenuButton onClick={onViewHistory}>
      View history
      <Icon variant="ClockCounterClockwiseIcon" size={16} />
    </Button>
  )

  const actions = !source ? null : needsInput ? (
    <SplitButton
      variant="secondary"
      buttonProps={{
        children: 'Choose an install',
        onClick: onEditConfig,
      }}
      dropdownProps={{
        id: 'pull-request-preview-actions',
        alignment: 'right',
        children: <Menu>{historyItem}</Menu>,
      }}
    />
  ) : (
    <SplitButton
      variant="secondary"
      buttonProps={{
        children: 'Re-run preview',
        onClick: onRerun,
        disabled: !!rerunDisabledReason,
        tooltipProps: rerunDisabledReason
          ? {
              position: 'bottom',
              tipContent: (
                <Text variant="subtext">{rerunDisabledReason}</Text>
              ),
            }
          : undefined,
      }}
      dropdownProps={{
        id: 'pull-request-preview-actions',
        alignment: 'right',
        children: (
          <Menu>
            <Button isMenuButton onClick={onEditConfig}>
              Change preview settings
              <Icon variant="GearIcon" size={16} />
            </Button>
            {historyItem}
          </Menu>
        ),
      }}
    />
  )

  return (
    <>
      {backLink}
      <DetailHeader
        backLink={false}
        loading={isLoading && !source}
        title={
          source
            ? `#${source.pr_number} ${source.title || ''}`.trim()
            : 'Pull request'
        }
        status={
          source ? (
            <span className="flex flex-wrap items-center gap-2">
              <Badge size="sm" theme="success">
                open
              </Badge>
              {source.is_draft ? <Badge size="sm">Draft</Badge> : null}
              {inFlight ? (
                <Badge size="sm" theme="info">
                  {inFlight}
                </Badge>
              ) : null}
              {(source.labels ?? []).map((label) => {
                const color = githubLabelColor(label.color)
                return (
                  <Badge
                    key={label.name}
                    size="sm"
                    theme={color ? 'none' : 'default'}
                    className={color ? 'label-badge-value' : undefined}
                    style={
                      color
                        ? ({ '--label-color': color } as CSSProperties)
                        : undefined
                    }
                  >
                    {label.name}
                  </Badge>
                )
              })}
            </span>
          ) : null
        }
        description={
          source ? (
            <span className="flex flex-wrap items-center gap-x-2 gap-y-1">
              {source.url ? (
                <Link href={source.url} isExternal variant="inline">
                  <Icon variant="GitHub" size={12} />
                  {repo || 'GitHub'}
                </Link>
              ) : null}
              {source.head_ref ? (
                <Text variant="subtext" theme="neutral" family="mono" flex>
                  <Icon variant="GitBranchIcon" />
                  {source.head_ref}
                  {baseRef ? ` → ${baseRef}` : ''}
                </Text>
              ) : null}
              {source.head_sha ? (
                <CommitLink sha={source.head_sha} repo={repo} />
              ) : null}
              {source.author ? (
                <Text variant="subtext" theme="neutral">
                  {source.author}
                </Text>
              ) : null}
              {source.created_at ? (
                <span className="inline-flex items-center gap-1">
                  <Text variant="subtext" theme="neutral">
                    opened
                  </Text>
                  <Time
                    time={source.created_at}
                    format="relative"
                    variant="subtext"
                    theme="neutral"
                  />
                </span>
              ) : null}
            </span>
          ) : null
        }
        actions={actions}
      />
    </>
  )
}

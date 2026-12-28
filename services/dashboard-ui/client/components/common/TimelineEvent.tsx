import React from 'react'
import { cn } from '@/utils/classnames'
import { humanize } from '@/utils/string-utils'
import { Badge, type IBadge } from './Badge'
import { Status, type TStatusType } from './Status'
import { Text } from './Text'
import { Time } from './Time'
import { Tooltip } from './Tooltip'

export interface ITimelineEvent
  extends Omit<React.HTMLAttributes<HTMLDivElement>, 'children' | 'title'> {
  actions?: React.ReactNode
  additionalCaption?: React.ReactNode | string
  badge?: IBadge
  caption?: React.ReactNode | string
  createdAt: string
  createdBy?: React.ReactNode
  status: TStatusType
  title: React.ReactNode | string
  underline?: React.ReactNode | string
}

export const TimelineEvent = ({
  actions,
  additionalCaption,
  badge,
  caption,
  className,
  createdAt,
  createdBy,
  status,
  title,
  underline,
  ...props
}: ITimelineEvent) => {
  return (
    <div
      className={cn(
        'flex py-4 gap-6 relative w-full items-start',
        "[&:before]:content-[''] [&:before]:absolute [&:before]:top-0 [&:before]:left-[0.813rem] [&:before]:w-px [&:before]:h-full [&:before]:border-l [&:before]:border-solid",
        '[&:first-child:before]:h-[calc(100%-1.5rem)] [&:first-child:before]:top-[1.5rem]',
        '[&:last-child:before]:h-[1.5rem]',
        '[&:only-child:before]:h-0',
        className
      )}
      {...props}
    >
      <Tooltip
        tipContentClassName="flex"
        tipContent={
          <Text variant="subtext" family="mono">
            {humanize(status)}
          </Text>
        }
        position="right"
      >
        <Status
          status={status}
          variant="timeline"
          isWithoutText
          className="relative z-1"
        />
      </Tooltip>
      <div className="min-w-0 flex-1">
        <hgroup className="w-full flex items-center justify-between gap-3">
          <Text variant="body" weight="strong" className="min-w-0 truncate">
            {title}
          </Text>

          <span className="flex shrink-0 items-center gap-2">
            <Text variant="subtext" theme="neutral">
              <Time time={createdAt} format="relative" variant="subtext" />{' '}
              {createdBy ? <>by {createdBy}</> : null}
            </Text>
            {actions ? <span className="shrink-0">{actions}</span> : null}
          </span>
        </hgroup>
        <span className="flex items-center gap-2">
          {caption ? (
            <Text variant="subtext" theme="neutral">
              {caption}
            </Text>
          ) : null}{' '}
          {additionalCaption ? (
            <Text variant="subtext" theme="neutral">
              {additionalCaption}
            </Text>
          ) : null}
          {badge?.children ? <Badge size="sm" {...badge} /> : null}
        </span>
        {underline ? <div className="min-w-0">{underline}</div> : null}
      </div>
    </div>
  )
}

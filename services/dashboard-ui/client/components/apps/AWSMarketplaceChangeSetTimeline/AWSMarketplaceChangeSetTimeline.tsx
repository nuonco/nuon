import { Badge } from '@/components/common/Badge'
import { EmptyState } from '@/components/common/EmptyState'
import { Hash } from '@/components/common/Hash'
import { ClickToCopy } from '@/components/common/ClickToCopy'
import { Text } from '@/components/common/Text'
import { Time } from '@/components/common/Time'
import { Timeline } from '@/components/common/Timeline'
import { TimelineEvent } from '@/components/common/TimelineEvent'
import type { TAWSMarketplaceChangeSet } from '@/types'
import { humanize } from '@/utils/string-utils'

const CHANGE_SET_TITLES: Record<string, string> = {
  quick_launch_template: 'Quick Launch template',
  container_version: 'Container version',
  fulfillment_url: 'Fulfillment URL',
}

interface IAWSMarketplaceChangeSetTimeline {
  changeSets: TAWSMarketplaceChangeSet[]
  isEmpty: boolean
  isLoading?: boolean
  pagination: { hasNext: boolean; offset: number; limit: number }
}

export const AWSMarketplaceChangeSetTimeline = ({
  changeSets,
  isEmpty,
  isLoading,
  pagination,
}: IAWSMarketplaceChangeSetTimeline) => {
  if (isLoading) {
    return <Text loading loadingWidth={40} />
  }

  if (isEmpty) {
    return (
      <EmptyState
        emptyTitle="No change sets yet"
        emptyMessage="Change sets appear here after Nuon submits a template or container version to AWS Marketplace."
        variant="history"
      />
    )
  }

  return (
    <Timeline<TAWSMarketplaceChangeSet>
      events={changeSets}
      pagination={pagination}
      getEventKey={(cs) => cs.id}
      renderEvent={(cs) => (
        <TimelineEvent
          key={cs.id}
          createdAt={cs.created_at}
          status={cs.status}
          title={CHANGE_SET_TITLES[cs.kind ?? ''] ?? humanize(cs.kind)}
          caption={
            <Text family="mono" variant="subtext" theme="neutral">
              <ClickToCopy>{cs.change_set_id}</ClickToCopy>
            </Text>
          }
          additionalCaption={
            cs.version ? (
              <Badge variant="code" size="sm">
                {cs.version}
              </Badge>
            ) : cs.package_hash ? (
              <Hash hash={cs.package_hash} variant="subtext" />
            ) : null
          }
          underline={<ChangeSetOutcome changeSet={cs} />}
        />
      )}
    />
  )
}

const ChangeSetOutcome = ({
  changeSet: cs,
}: {
  changeSet: TAWSMarketplaceChangeSet
}) => {
  if (cs.status === 'failed') {
    const count = cs.findings?.length ?? 0
    return (
      <span className="flex flex-col gap-1 mt-2">
        <Text variant="label" theme="error">
          {count > 0
            ? `Rejected with ${count} ${count === 1 ? 'finding' : 'findings'}`
            : cs.failure_description || 'Rejected by AWS Marketplace'}
        </Text>
        {cs.findings?.[0]?.message ? (
          <Text variant="label" theme="neutral" className="line-clamp-2">
            {cs.findings[0].message}
          </Text>
        ) : null}
      </span>
    )
  }
  if (cs.finished_at) {
    return (
      <Text variant="label" theme="neutral" className="mt-2">
        {cs.status === 'succeeded' ? 'Applied' : humanize(cs.status)}{' '}
        <Time time={cs.finished_at} format="relative" variant="label" />
      </Text>
    )
  }
  return (
    <Text variant="label" theme="neutral" className="mt-2">
      Waiting on AWS Marketplace
    </Text>
  )
}

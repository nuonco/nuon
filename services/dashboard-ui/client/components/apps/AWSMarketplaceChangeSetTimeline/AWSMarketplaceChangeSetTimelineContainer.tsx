import { useSearchParams } from 'react-router'
import { useApp } from '@/hooks/use-app'
import { useOrg } from '@/hooks/use-org'
import { useRefreshErrorToast } from '@/hooks/use-refresh-error-toast'
import { getAppAWSMarketplaceChangeSets } from '@/lib'
import { useSSETimelineQuery } from '@/lib/sse/use-sse-timeline-query'
import { AWSMarketplaceChangeSetTimeline } from './AWSMarketplaceChangeSetTimeline'

const LIMIT = 10

export const AWSMarketplaceChangeSetTimelineContainer = () => {
  const { org } = useOrg()
  const { app } = useApp()
  const [searchParams] = useSearchParams()
  const offset = Math.max(0, Number(searchParams.get('offset')) || 0)
  const onRefreshError = useRefreshErrorToast()

  const { data: result, isLoading } = useSSETimelineQuery({
    sseUrl:
      org?.id && app?.id
        ? `/api/orgs/${org.id}/apps/${app.id}/aws-marketplace/change-sets/sse?limit=${LIMIT}&offset=${offset}`
        : undefined,
    queryKey: ['aws-marketplace-change-sets', org?.id, app?.id, offset],
    queryFn: () =>
      getAppAWSMarketplaceChangeSets({
        orgId: org.id,
        appId: app.id,
        limit: LIMIT,
        offset,
      }),
    enabled: !!org?.id && !!app?.id,
    shouldPoll: true,
    pollInterval: 15000,
    eventName: 'aws-marketplace-change-sets',
    onError: onRefreshError,
  })

  const changeSets = result?.data ?? []

  return (
    <AWSMarketplaceChangeSetTimeline
      changeSets={changeSets}
      isLoading={isLoading && !result}
      isEmpty={changeSets.length === 0 && offset === 0}
      pagination={{
        hasNext: result?.pagination?.hasNext ?? false,
        offset,
        limit: LIMIT,
      }}
    />
  )
}

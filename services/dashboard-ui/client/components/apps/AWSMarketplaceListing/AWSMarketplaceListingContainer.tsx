import { useEffect, useState } from 'react'
import { AWSMarketplaceChangeSetTimeline } from '@/components/apps/AWSMarketplaceChangeSetTimeline'
import { EmptyState } from '@/components/common/EmptyState'
import { Link } from '@/components/common/Link'
import { PageSection } from '@/components/layout/PageSection'
import { useApp } from '@/hooks/use-app'
import { useOrg } from '@/hooks/use-org'
import { useRefreshErrorToast } from '@/hooks/use-refresh-error-toast'
import { getAppAWSMarketplaceListing } from '@/lib'
import { useSSEResourceQuery } from '@/lib/sse/use-sse-resource-query'
import type { TAWSMarketplaceListing } from '@/types'
import { AWSMarketplaceListing } from './AWSMarketplaceListing'

const isListingSettled = (listing: TAWSMarketplaceListing | undefined) =>
  !!listing && listing.status !== 'in_progress'

export const AWSMarketplaceListingContainer = () => {
  const { org } = useOrg()
  const { app } = useApp()
  const onRefreshError = useRefreshErrorToast()
  const [hasListing, setHasListing] = useState(false)

  const {
    data: listing,
    isLoading,
    error,
  } = useSSEResourceQuery<TAWSMarketplaceListing>({
    sseUrl:
      org?.id && app?.id
        ? `/api/orgs/${org.id}/apps/${app.id}/aws-marketplace/listing/sse`
        : undefined,
    queryKey: ['aws-marketplace-listing', org?.id, app?.id],
    queryFn: () =>
      getAppAWSMarketplaceListing({ orgId: org.id, appId: app.id }),
    enabled: !!org?.id && !!app?.id,
    shouldPoll: hasListing,
    eventName: 'aws-marketplace-listing',
    isFinished: isListingSettled,
    fallbackPollMs: 15000,
    onError: onRefreshError,
  })

  useEffect(() => {
    setHasListing(Boolean(listing))
  }, [listing])

  if (error && !listing) {
    return (
      <PageSection>
        <EmptyState
          emptyTitle="No AWS Marketplace listing found"
          emptyMessage="Add an aws_marketplace config with a seller connection to this app, then sync it."
          action={
            <Link href="https://docs.nuon.co/config-ref/aws-marketplace" isExternal>
              View docs
            </Link>
          }
        />
      </PageSection>
    )
  }

  return (
    <AWSMarketplaceListing
      appId={app?.id}
      listing={listing}
      isLoading={isLoading && !listing}
      orgId={org?.id}
      history={<AWSMarketplaceChangeSetTimeline />}
    />
  )
}

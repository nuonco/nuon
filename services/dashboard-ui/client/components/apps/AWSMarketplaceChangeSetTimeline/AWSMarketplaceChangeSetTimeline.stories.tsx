export default {
  title: 'Features / Apps / AWS Marketplace / Change history',
}

import { AWSMarketplaceChangeSetTimeline } from './AWSMarketplaceChangeSetTimeline'
import { mockChangeSets } from './AWSMarketplaceChangeSetTimeline.fixtures'

const pagination = { hasNext: false, offset: 0, limit: 10 }

export const Default = () => (
  <AWSMarketplaceChangeSetTimeline
    changeSets={mockChangeSets}
    isEmpty={false}
    pagination={pagination}
  />
)

export const Empty = () => (
  <AWSMarketplaceChangeSetTimeline
    changeSets={[]}
    isEmpty
    pagination={pagination}
  />
)

export const Loading = () => (
  <AWSMarketplaceChangeSetTimeline
    changeSets={[]}
    isEmpty={false}
    isLoading
    pagination={pagination}
  />
)

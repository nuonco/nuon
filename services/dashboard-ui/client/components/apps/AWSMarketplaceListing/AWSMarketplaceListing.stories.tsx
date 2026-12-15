export default {
  title: 'Features / Apps / AWS Marketplace / Listing',
}

import { AWSMarketplaceChangeSetTimeline } from '@/components/apps/AWSMarketplaceChangeSetTimeline/AWSMarketplaceChangeSetTimeline'
import { mockChangeSets } from '@/components/apps/AWSMarketplaceChangeSetTimeline/AWSMarketplaceChangeSetTimeline.fixtures'
import type { TAWSMarketplaceListing } from '@/types'
import { AWSMarketplaceListing } from './AWSMarketplaceListing'

const fulfillment = 'https://api.example.com/v1/aws-marketplace/fulfillment'
const launch = 'https://api.example.com/v1/aws-marketplace/launch'

const healthy: TAWSMarketplaceListing = {
  app_config_id: 'appcfg123',
  saas_product_id: 'prod-abc123example',
  container_product_id: 'prod-def456example',
  delivery_option_id: 'do-quicklaunch',
  seller_cloud_connection_id: 'clc0example123',
  seller_connection_status: 'verified',
  auto_publish_templates: true,
  status: 'limited',
  status_description: 'The listing is visible only to allowlisted AWS accounts.',
  product_title: 'Acme Platform',
  visibility: 'Limited',
  expected_fulfillment_url: fulfillment,
  expected_launch_url: launch,
  delivery_options: [
    {
      id: 'do-quicklaunch',
      title: 'Acme Platform (Quick Launch)',
      visibility: 'Limited',
      quick_launch: true,
      fulfillment_url: fulfillment,
      launch_url: launch,
      template_url: 'https://example.s3.amazonaws.com/pkg/stack.yaml',
    },
    {
      id: 'do-plain',
      title: 'Acme Platform',
      visibility: 'Public',
      quick_launch: false,
      fulfillment_url: fulfillment,
    },
  ],
  drift: [],
  latest_package: {
    hash: '9c1f4e2ab7d04f6e8a1b',
    submitted_hash: '9c1f4e2ab7d04f6e8a1b',
    app_config_id: 'appcfg123',
    template_url: 'https://example.s3.amazonaws.com/pkg/stack.yaml',
  },
  latest_change_set: mockChangeSets[2],
  checked_at: new Date().toISOString(),
}

const history = (
  <AWSMarketplaceChangeSetTimeline
    changeSets={mockChangeSets}
    isEmpty={false}
    pagination={{ hasNext: false, offset: 0, limit: 10 }}
  />
)

export const Healthy = () => (
  <AWSMarketplaceListing listing={healthy} orgId="org1" history={history} />
)

export const InProgress = () => (
  <AWSMarketplaceListing
    listing={{
      ...healthy,
      status: 'in_progress',
      status_description:
        'AWS Marketplace is processing change set 7p9t24t6lsy5o2d27el35yqcz.',
      latest_change_set: mockChangeSets[0],
    }}
    orgId="org1"
    history={history}
  />
)

export const Rejected = () => (
  <AWSMarketplaceListing
    listing={{
      ...healthy,
      status: 'failed',
      status_description:
        'AWS Marketplace rejected change set 8lc6mpw8gege4skyhhvuefhrl. The listing is unchanged.',
      latest_change_set: {
        ...mockChangeSets[1],
        report_url: 'https://d111111abcdef8.cloudfront.net/prod-abc123example/report',
      },
      latest_package: { ...healthy.latest_package!, submitted_hash: 'old' },
    }}
    orgId="org1"
    history={history}
  />
)

export const Drifted = () => (
  <AWSMarketplaceListing
    listing={{
      ...healthy,
      delivery_options: [
        healthy.delivery_options![0],
        {
          ...healthy.delivery_options![1],
          fulfillment_url: 'https://old.example.com/v1/aws-marketplace/fulfillment',
        },
      ],
      drift: [
        {
          delivery_option_id: 'do-plain',
          field: 'fulfillment_url',
          expected: fulfillment,
          live: 'https://old.example.com/v1/aws-marketplace/fulfillment',
        },
      ],
    }}
    orgId="org1"
    history={history}
  />
)

export const SellerUnreachable = () => (
  <AWSMarketplaceListing
    listing={{
      ...healthy,
      status: 'unknown',
      status_description:
        'The seller connection could not be used to read the listing from AWS Marketplace.',
      live_error:
        'unable to assume seller role: InvalidIdentityToken: The web identity token provided could not be validated.',
      visibility: undefined,
      product_title: undefined,
      delivery_options: [],
      latest_package: undefined,
    }}
    orgId="org1"
    history={history}
  />
)

export const Loading = () => (
  <AWSMarketplaceListing isLoading orgId="org1" history={history} />
)

import type { ReactNode } from 'react'
import { Badge } from '@/components/common/Badge'
import { Banner } from '@/components/common/Banner'
import { Card } from '@/components/common/Card'
import { CodeBlock } from '@/components/common/CodeBlock'
import { Hash } from '@/components/common/Hash'
import { ClickToCopy } from '@/components/common/ClickToCopy'
import { LabeledStatus } from '@/components/common/LabeledStatus'
import { LabeledValue } from '@/components/common/LabeledValue'
import { Link } from '@/components/common/Link'
import { PropertyGrid } from '@/components/common/PropertyGrid'
import { Status } from '@/components/common/Status'
import { Text } from '@/components/common/Text'
import { Time } from '@/components/common/Time'
import { DetailHeader } from '@/components/layout/DetailHeader'
import { DetailPage } from '@/components/layout/DetailPage'
import { SectionHeader } from '@/components/layout/SectionHeader'
import type {
  TAWSMarketplaceChangeSet,
  TAWSMarketplaceDeliveryOption,
  TAWSMarketplaceDrift,
  TAWSMarketplaceListing,
} from '@/types'

export interface IAWSMarketplaceListing {
  appId?: string
  history: ReactNode
  isLoading?: boolean
  listing?: TAWSMarketplaceListing
  orgId?: string
}

const LISTING_DRIFT_PREFIX = 'listing.'

const isListingDrift = (d: TAWSMarketplaceDrift) =>
  !!d.field?.startsWith(LISTING_DRIFT_PREFIX)

export const AWSMarketplaceListing = ({
  appId,
  history,
  isLoading,
  listing,
  orgId,
}: IAWSMarketplaceListing) => (
  <DetailPage
    header={
      <DetailHeader
        backLink={false}
        title={listing?.product_title || 'AWS Marketplace listing'}
        description="The listing as AWS Marketplace serves it, compared with what this control plane expects."
        identity={
          listing?.saas_product_id ? (
            <ExternalID>{listing.saas_product_id}</ExternalID>
          ) : null
        }
        loading={isLoading}
        metadata={<ListingMetadata listing={listing} isLoading={isLoading} orgId={orgId} />}
      />
    }
    banners={listing ? <ListingBanners listing={listing} /> : null}
  >
    <SectionHeader
      title="Listing"
      description="Product content, pricing, and allowlist that Nuon manages from the app's aws_marketplace.listing config."
    />
    <ManagedListing listing={listing} isLoading={isLoading} appId={appId} />

    <SectionHeader
      title="Delivery options"
      description="Where AWS Marketplace sends buyers after they subscribe and when they launch the product."
    />
    <DeliveryOptions listing={listing} isLoading={isLoading} />

    <SectionHeader
      title="Latest package"
      description="The CloudFormation package Nuon last staged in the seller bucket."
    />
    <LatestPackage listing={listing} isLoading={isLoading} />

    <SectionHeader
      title="Change history"
      description="Change sets Nuon started on this listing, newest first."
    />
    {history}
  </DetailPage>
)

const ListingMetadata = ({
  isLoading,
  listing,
  orgId,
}: {
  isLoading?: boolean
  listing?: TAWSMarketplaceListing
  orgId?: string
}) => (
  <>
    <LabeledStatus
      label="Listing"
      loading={isLoading}
      statusProps={listing ? { status: listing.status } : undefined}
      tooltipProps={
        listing?.status_description
          ? {
              tipContentClassName: 'max-w-xs whitespace-normal',
              tipContent: listing.status_description,
            }
          : undefined
      }
    />
    <LabeledValue label="Visibility" loading={isLoading}>
      <Text variant="subtext">{listing?.visibility || 'Unknown'}</Text>
    </LabeledValue>
    <LabeledValue label="Seller connection" loading={isLoading}>
      {listing?.seller_cloud_connection_id ? (
        <span className="flex items-center gap-2">
          <Link
            href={`/${orgId}/settings/cloud-connections/${listing.seller_cloud_connection_id}`}
            variant="inline"
          >
            <Text variant="subtext" family="mono">
              {listing.seller_cloud_connection_id}
            </Text>
          </Link>
          {listing.seller_connection_status ? (
            <Status status={listing.seller_connection_status} />
          ) : null}
        </span>
      ) : null}
    </LabeledValue>
    {listing?.container_product_id ? (
      <LabeledValue label="Container product">
        <ExternalID>{listing.container_product_id}</ExternalID>
      </LabeledValue>
    ) : null}
    <LabeledValue label="Template publishing" loading={isLoading}>
      <Text variant="subtext">
        {listing?.auto_publish_templates ? 'Automatic' : 'Manual'}
      </Text>
    </LabeledValue>
    <LabeledValue label="Checked" loading={isLoading}>
      {listing?.checked_at ? (
        <Time time={listing.checked_at} format="relative" variant="subtext" />
      ) : null}
    </LabeledValue>
  </>
)

const ListingBanners = ({ listing }: { listing: TAWSMarketplaceListing }) => {
  const cs = listing.latest_change_set
  const drift = (listing.drift ?? []).filter((d) => !isListingDrift(d))
  const listingDrift = (listing.drift ?? []).filter(isListingDrift)
  return (
    <>
      {listing.status === 'failed' && cs ? <RejectedChangeSet changeSet={cs} /> : null}
      {listing.status === 'in_progress' && cs ? (
        <Banner theme="info">
          <div className="flex flex-col gap-1">
            <Text weight="strong">{listing.status_description}</Text>
            <Text>
              A template change usually finishes within an hour. A change that
              needs AWS review can take several days. This page updates on its
              own.
            </Text>
          </div>
        </Banner>
      ) : null}
      {listing.live_error ? (
        <Banner theme="warn">
          <div className="flex w-full min-w-0 flex-col gap-2">
            <Text weight="strong">
              {listing.status_description ||
                'The listing could not be read from AWS Marketplace.'}
            </Text>
            <CodeBlock language="text" wrapLongLines>
              {listing.live_error}
            </CodeBlock>
          </div>
        </Banner>
      ) : null}
      {drift.length > 0 && listing.status !== 'in_progress' ? (
        <Banner theme="warn">
          <div className="flex flex-col gap-1">
            <Text weight="strong">
              {drift.length === 1
                ? '1 delivery URL differs from this control plane'
                : `${drift.length} delivery URLs differ from this control plane`}
            </Text>
            <Text>
              Buyers are sent to the URL AWS Marketplace has on file. Each{' '}
              <Text as="span" family="mono">
                nuon marketplace stage --submit
              </Text>{' '}
              updates one delivery option. After its change set finishes, run
              it again for each option that still differs.
            </Text>
          </div>
        </Banner>
      ) : null}
      {listingDrift.length > 0 && listing.status !== 'in_progress' ? (
        <Banner theme="warn">
          <div className="flex flex-col gap-1">
            <Text weight="strong">
              {listingDrift.length === 1
                ? '1 listing field differs from the app config'
                : `${listingDrift.length} listing fields differ from the app config`}
            </Text>
            <Text>The next app sync updates the listing to match.</Text>
          </div>
        </Banner>
      ) : null}
    </>
  )
}

const ManagedListing = ({
  appId,
  isLoading,
  listing,
}: {
  appId?: string
  isLoading?: boolean
  listing?: TAWSMarketplaceListing
}) => {
  if (isLoading) {
    return (
      <Card>
        <div className="flex flex-wrap gap-x-8 gap-y-4">
          <LabeledStatus label="Status" loading />
          <LabeledValue label="Offer" loading />
          <LabeledValue label="Quick Launch option" loading />
          <LabeledValue label="Public request" loading />
        </div>
      </Card>
    )
  }
  const managed = listing?.managed_listing
  const appFlag = appId ? ` --app-id ${appId}` : ''
  if (!managed) {
    if (listing?.listing_configured && !listing.saas_product_id) {
      return (
        <Card>
          <div className="flex flex-col gap-3">
            <Text weight="strong">No listing has been created yet</Text>
            <Text variant="subtext">
              Nuon creates the product, a Quick Launch delivery option, and a
              free contract offer from the listing block. AWS scans the template
              first, which takes about 15 minutes.
            </Text>
            <CodeBlock language="bash">{`nuon marketplace listing create${appFlag} --wait`}</CodeBlock>
          </div>
        </Card>
      )
    }
    return (
      <Text variant="subtext" theme="neutral">
        This listing is edited in the AWS Marketplace Management Portal. Add a
        listing block to aws_marketplace to manage it from config.
      </Text>
    )
  }
  const drift = (listing?.drift ?? []).filter(isListingDrift)
  return (
    <>
      <Card>
        <div className="flex flex-wrap gap-x-8 gap-y-4">
          <LabeledStatus
            label="Status"
            statusProps={{ status: managed.status }}
            tooltipProps={
              managed.status_description
                ? {
                    tipContentClassName: 'max-w-xs whitespace-normal',
                    tipContent: managed.status_description,
                  }
                : undefined
            }
          />
          <LabeledValue label="Offer">
            {managed.offer_id ? (
              <ExternalID>{managed.offer_id}</ExternalID>
            ) : (
              <Text variant="subtext" theme="neutral">
                Not created yet
              </Text>
            )}
          </LabeledValue>
          <LabeledValue label="Quick Launch option">
            {managed.quick_launch_delivery_option_id ? (
              <ExternalID>{managed.quick_launch_delivery_option_id}</ExternalID>
            ) : (
              <Text variant="subtext" theme="neutral">
                Not created yet
              </Text>
            )}
          </LabeledValue>
          <LabeledValue label="Public request">
            <Text variant="subtext">
              {managed.publish_requested ? 'Submitted' : 'Not requested'}
            </Text>
          </LabeledValue>
        </div>
      </Card>
      {managed.saas_product_id ? (
        <PropertyGrid<TAWSMarketplaceDrift>
          values={drift}
          gridTemplate="minmax(10rem, 1fr) minmax(16rem, 2fr) minmax(16rem, 2fr)"
          emptyStateProps={{
            emptyTitle: 'Listing matches config',
            emptyMessage: 'Every field Nuon manages matches the app config.',
            size: 'sm',
            variant: 'table',
          }}
          columns={[
            {
              key: 'field',
              header: 'Field',
              render: (value) => (
                <Text variant="subtext" family="mono">
                  {String(value ?? '').slice(LISTING_DRIFT_PREFIX.length)}
                </Text>
              ),
            },
            {
              key: 'expected',
              header: 'Config',
              render: (value) => (
                <Text variant="subtext" className="whitespace-pre-wrap break-words">
                  {String(value || 'Not set')}
                </Text>
              ),
            },
            {
              key: 'live',
              header: 'AWS Marketplace',
              render: (value) => (
                <Text variant="subtext" className="whitespace-pre-wrap break-words">
                  {String(value || 'Not set')}
                </Text>
              ),
            },
          ]}
        />
      ) : null}
      {managed.status === 'limited' ? (
        <div className="flex flex-col gap-2">
          <Text variant="subtext">
            The listing is visible only to the allowlist. To open it to every
            AWS account, set visibility = &quot;public&quot; in the listing
            block, sync, then request a public listing. AWS reviews the request,
            which can take several days.
          </Text>
          <CodeBlock language="bash">{`nuon marketplace listing publish${appFlag}`}</CodeBlock>
        </div>
      ) : null}
    </>
  )
}

const AUTO_PUBLISH_FAILURE_CODE = 'NUON_AUTO_PUBLISH_FAILED'

const RejectedChangeSet = ({
  changeSet: cs,
}: {
  changeSet: TAWSMarketplaceChangeSet
}) => {
  const findings = cs.findings ?? []
  const autoPublishFailed = cs.failure_code === AUTO_PUBLISH_FAILURE_CODE
  return (
    <Banner theme="error">
      <div className="flex w-full min-w-0 flex-col gap-3">
        <div className="flex items-center justify-between gap-4">
          {autoPublishFailed ? (
            <Text weight="strong">Automatic template publish failed</Text>
          ) : (
            <Text weight="strong">
              AWS Marketplace rejected change set{' '}
              <Text as="span" family="mono">
                {cs.change_set_id}
              </Text>
            </Text>
          )}
          {cs.report_url ? (
            <Link href={cs.report_url} isExternal>
              View scan report
            </Link>
          ) : null}
        </div>
        <Text>The listing kept its previous version.</Text>
        {findings.length > 0 ? (
          <ol className="flex flex-col gap-3">
            {findings.map((f, i) => (
              <li key={i} className="flex flex-col gap-1">
                <Text className="whitespace-pre-wrap">{f.message}</Text>
                {f.logical_ids?.length ? (
                  <span className="flex flex-wrap gap-1">
                    {f.logical_ids.map((id) => (
                      <Badge key={id} variant="code" size="sm">
                        {id}
                      </Badge>
                    ))}
                  </span>
                ) : null}
              </li>
            ))}
          </ol>
        ) : cs.failure_description ? (
          <Text className="whitespace-pre-wrap">{cs.failure_description}</Text>
        ) : null}
      </div>
    </Banner>
  )
}

type TDeliveryOptionRow = TAWSMarketplaceDeliveryOption & {
  drift: TAWSMarketplaceDrift[]
}

const DeliveryOptions = ({
  isLoading,
  listing,
}: {
  isLoading?: boolean
  listing?: TAWSMarketplaceListing
}) => {
  if (isLoading) {
    return <Text loading loadingWidth={60} />
  }
  const rows: TDeliveryOptionRow[] = (listing?.delivery_options ?? []).map(
    (opt) => ({
      ...opt,
      drift: (listing?.drift ?? []).filter(
        (d) => d.delivery_option_id === opt.id
      ),
    })
  )
  return (
    <PropertyGrid<TDeliveryOptionRow>
      values={rows}
      gridTemplate="minmax(12rem, 1fr) 7rem minmax(16rem, 2fr) minmax(16rem, 2fr)"
      emptyStateProps={{
        emptyTitle: 'No delivery options found',
        emptyMessage: listing?.live_error
          ? 'Delivery options appear once the listing can be read from AWS Marketplace.'
          : 'This listing has no SaaS delivery options.',
        size: 'sm',
        variant: 'table',
      }}
      columns={[
        {
          key: 'title',
          header: 'Delivery option',
          render: (_, row) => (
            <span className="flex flex-col gap-1 min-w-0">
              <Text variant="subtext" weight="strong">
                {row.title || (row.quick_launch ? 'Quick Launch' : 'SaaS URL')}
              </Text>
              <ExternalID>{row.id}</ExternalID>
            </span>
          ),
        },
        {
          key: 'visibility',
          header: 'Visibility',
          render: (value) => <Text variant="subtext">{String(value ?? '')}</Text>,
        },
        {
          key: 'fulfillment_url',
          header: 'Fulfillment URL',
          render: (value, row) => (
            <DeliveryURL
              live={value as string | undefined}
              drift={row.drift.find((d) => d.field === 'fulfillment_url')}
            />
          ),
        },
        {
          key: 'launch_url',
          header: 'Launch URL',
          render: (value, row) =>
            row.quick_launch ? (
              <DeliveryURL
                live={value as string | undefined}
                drift={row.drift.find((d) => d.field === 'launch_url')}
              />
            ) : (
              <Text variant="subtext" theme="neutral">
                Not used
              </Text>
            ),
        },
      ]}
    />
  )
}

const DeliveryURL = ({
  drift,
  live,
}: {
  drift?: TAWSMarketplaceDrift
  live?: string
}) => (
  <span className="flex flex-col gap-1 min-w-0">
    <Text variant="subtext" family="mono" className="break-all">
      {live || 'Not set'}
    </Text>
    {drift ? (
      <Text variant="label" theme="warn" className="break-all">
        Expected {drift.expected}
      </Text>
    ) : null}
  </span>
)

const LatestPackage = ({
  isLoading,
  listing,
}: {
  isLoading?: boolean
  listing?: TAWSMarketplaceListing
}) => {
  const pkg = listing?.latest_package
  if (!isLoading && !pkg) {
    return (
      <Text variant="subtext" theme="neutral">
        No package has been staged yet. Stage one with nuon marketplace stage.
      </Text>
    )
  }
  const submitted =
    !!pkg?.hash &&
    pkg.submitted_hash === pkg.hash &&
    !!listing?.saas_product_id &&
    pkg.submitted_product_id === listing.saas_product_id
  return (
    <Card>
      <div className="flex flex-wrap gap-x-8 gap-y-4">
        <LabeledValue label="Package" loading={isLoading}>
          {pkg?.hash ? <Hash hash={pkg.hash} variant="subtext" /> : null}
        </LabeledValue>
        <LabeledValue label="Submitted" loading={isLoading}>
          <Text variant="subtext">
            {submitted ? 'Yes' : 'Not submitted yet'}
          </Text>
        </LabeledValue>
        {pkg?.template_url ? (
          <LabeledValue label="Template">
            <Link href={pkg.template_url} isExternal>
              View template
            </Link>
          </LabeledValue>
        ) : null}
      </div>
    </Card>
  )
}

export const ExternalID = ({ children }: { children: string }) => (
  <Text family="mono" variant="subtext" theme="neutral">
    <ClickToCopy>{children}</ClickToCopy>
  </Text>
)

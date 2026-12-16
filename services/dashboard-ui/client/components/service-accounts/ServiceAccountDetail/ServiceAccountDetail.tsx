import type { ReactNode } from 'react'
import { Banner } from '@/components/common/Banner'
import { Link } from '@/components/common/Link'
import { LabeledValue } from '@/components/common/LabeledValue'
import { Text } from '@/components/common/Text'
import { Time } from '@/components/common/Time'
import { FormErrorBanner } from '@/components/common/form/FormErrorBanner'
import { DetailHeader } from '@/components/layout/DetailHeader'
import { DetailPage } from '@/components/layout/DetailPage'
import { SectionHeader } from '@/components/layout/SectionHeader'
import type { TAPIError, TServiceAccount } from '@/types'
import { serviceAccountOwner } from '../ServiceAccountsTable/ServiceAccountsTable'

export interface IServiceAccountDetail {
  account?: TServiceAccount
  orgId: string
  error?: TAPIError | null
  actions?: ReactNode
  accessAction?: ReactNode
  tokenAction?: ReactNode
  roles: ReactNode
  tokens: ReactNode
}

export const ServiceAccountDetail = ({
  account,
  orgId,
  error,
  actions,
  accessAction,
  tokenAction,
  roles,
  tokens,
}: IServiceAccountDetail) => {
  const owner = serviceAccountOwner(account?.managed_service_account, orgId)

  return (
    <DetailPage
      header={
        <DetailHeader
          backLink={false}
          loading={!account && !error}
          title={account?.name || account?.email || 'Service account'}
          id={account?.id}
          actions={account ? actions : null}
          metadata={
            account ? (
              <>
                {account.email && account.email !== account.name ? (
                  <LabeledValue label="Identity">
                    <Text family="mono" variant="subtext">
                      {account.email}
                    </Text>
                  </LabeledValue>
                ) : null}
                <LabeledValue label="Created">
                  <Time
                    time={account.created_at}
                    format="relative"
                    variant="subtext"
                  />
                </LabeledValue>
              </>
            ) : null
          }
        />
      }
    >
      <FormErrorBanner
        error={error}
        fallback="Unable to load service account"
      />

      {account ? (
        <>
          {owner ? (
            <Banner theme="info">
              Nuon manages this account for {owner.kind.toLowerCase()}{' '}
              {owner.href ? (
                <Link href={owner.href} variant="inline">
                  {owner.name}
                </Link>
              ) : (
                owner.name
              )}
              . Its access can&apos;t be changed.
            </Banner>
          ) : null}

          <section className="flex flex-col gap-4">
            <SectionHeader
              title="Access"
              description="Roles this account holds and where they apply."
              actions={accessAction}
            />
            {roles}
          </section>

          <section className="flex flex-col gap-4">
            <SectionHeader
              title="Tokens"
              description="Tokens act with this account's current access, so access changes apply to all of them."
              actions={tokenAction}
            />
            {tokens}
          </section>
        </>
      ) : null}
    </DetailPage>
  )
}

import { useParams } from 'react-router'
import { Breadcrumbs } from '@/components/navigation/Breadcrumb'
import { PageTitle } from '@/components/navigation/PageTitle'
import { ServiceAccountDetail } from '@/components/service-accounts/ServiceAccountDetail'
import { useServiceAccount } from '@/components/service-accounts/ServiceAccountDetail/ServiceAccountDetailContainer'
import { useOrg } from '@/hooks/use-org'

export const ServiceAccount = () => {
  const { accountId } = useParams()
  const { org } = useOrg()
  const { data: account } = useServiceAccount(org?.id, accountId)
  const name = account?.name || account?.email || 'Service account'

  return (
    <>
      <PageTitle title={name} />
      <Breadcrumbs
        breadcrumbs={[
          { path: `/${org?.id}`, text: org?.name },
          { path: `/${org?.id}/settings`, text: 'Settings' },
          {
            path: `/${org?.id}/settings/service-accounts`,
            text: 'Service accounts',
          },
          {
            path: `/${org?.id}/settings/service-accounts/${accountId}`,
            text: name,
          },
        ]}
      />
      <ServiceAccountDetail orgId={org?.id ?? ''} accountId={accountId!} />
    </>
  )
}

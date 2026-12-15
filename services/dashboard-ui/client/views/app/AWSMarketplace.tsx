import { AWSMarketplaceListing } from '@/components/apps/AWSMarketplaceListing'
import { Breadcrumbs } from '@/components/navigation/Breadcrumb'
import { PageTitle } from '@/components/navigation/PageTitle'
import { useApp } from '@/hooks/use-app'
import { useOrg } from '@/hooks/use-org'
import { useOrgFeatureFlag } from '@/hooks/use-org-feature-flag'
import { NotFound } from '@/views/NotFound'

export const AWSMarketplace = () => {
  const { org } = useOrg()
  const { app } = useApp()
  const hasAWSMarketplace = useOrgFeatureFlag('aws-marketplace')

  if (org && !hasAWSMarketplace) {
    return <NotFound />
  }

  return (
    <>
      <PageTitle segments={['AWS Marketplace', app?.name]} />
      <Breadcrumbs
        breadcrumbs={[
          { path: `/${org?.id}`, text: org?.name },
          { path: `/${org?.id}/apps`, text: 'Apps' },
          { path: `/${org?.id}/apps/${app?.id}`, text: app?.name },
          {
            path: `/${org?.id}/apps/${app?.id}/aws-marketplace`,
            text: 'AWS Marketplace',
          },
        ]}
      />
      <AWSMarketplaceListing />
    </>
  )
}

import { useParams } from 'react-router'
import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { PolicyDetail as PolicyDetailContent } from '@/components/policies/PolicyDetail'
import { Breadcrumbs } from '@/components/navigation/Breadcrumb'
import { PageTitle } from '@/components/navigation/PageTitle'
import { useApp } from '@/hooks/use-app'
import { useOrg } from '@/hooks/use-org'
import { getAppPolicy } from '@/lib'

export const PolicyDetail = () => {
  const { policyId, branchId } = useParams()
  const { org } = useOrg()
  const { app } = useApp()
  const appBase = branchId
    ? `/${org?.id}/apps/${app?.id}/branches/${branchId}`
    : `/${org?.id}/apps/${app?.id}`

  const { data: policy } = useQuery({
    placeholderData: keepPreviousData,
    queryKey: ['app-policy', org?.id, app?.id, policyId],
    queryFn: () =>
      getAppPolicy({ orgId: org.id, appId: app.id, policyId: policyId! }),
    enabled: !!org?.id && !!app?.id && !!policyId,
  })

  return (
    <>
      <PageTitle segments={[policy?.name ?? 'Policy', app?.name]} />
      <Breadcrumbs
        breadcrumbs={[
          { path: `/${org?.id}`, text: org?.name },
          { path: `/${org?.id}/apps`, text: 'Apps' },
          { path: `/${org?.id}/apps/${app?.id}`, text: app?.name },
          { path: `${appBase}/policies`, text: 'Policies' },
          {
            path: `${appBase}/policies/${policyId}`,
            text: policy?.name,
          },
        ]}
      />
      <PolicyDetailContent />
    </>
  )
}

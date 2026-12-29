import { useParams } from 'react-router'
import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { AppActionDetail } from '@/components/actions/AppActionDetail'
import { Breadcrumbs } from '@/components/navigation/Breadcrumb'
import { PageTitle } from '@/components/navigation/PageTitle'
import { useApp } from '@/hooks/use-app'
import { useOrg } from '@/hooks/use-org'
import { getAction } from '@/lib'

export const ActionDetail = () => {
  const { actionId, branchId } = useParams()
  const { org } = useOrg()
  const { app } = useApp()
  const appBase = branchId
    ? `/${org?.id}/apps/${app?.id}/branches/${branchId}`
    : `/${org?.id}/apps/${app?.id}`

  const { data: action } = useQuery({
    placeholderData: keepPreviousData,
    queryKey: ['action', org?.id, app?.id, actionId],
    queryFn: () =>
      getAction({ orgId: org.id, appId: app.id, actionId: actionId! }),
    enabled: !!org?.id && !!app?.id && !!actionId,
  })

  return (
    <>
      <PageTitle segments={[action?.name ?? 'Action', app?.name]} />
      <Breadcrumbs
        breadcrumbs={[
          { path: `/${org?.id}`, text: org?.name },
          { path: `/${org?.id}/apps`, text: 'Apps' },
          { path: `/${org?.id}/apps/${app?.id}`, text: app?.name },
          { path: `${appBase}/actions`, text: 'Actions' },
          {
            path: `${appBase}/actions/${actionId}`,
            text: action?.name,
          },
        ]}
      />
      <AppActionDetail />
    </>
  )
}

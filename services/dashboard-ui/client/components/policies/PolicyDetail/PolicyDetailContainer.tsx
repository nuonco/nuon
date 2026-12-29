import { useParams } from 'react-router'
import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { useApp } from '@/hooks/use-app'
import { useOrg } from '@/hooks/use-org'
import { getAppPolicy, getComponents } from '@/lib'
import { PolicyDetail } from './PolicyDetail'

export const PolicyDetailContainer = () => {
  const { policyId, branchId } = useParams()
  const { org } = useOrg()
  const { app } = useApp()
  const appBase = branchId
    ? `/${org?.id}/apps/${app?.id}/branches/${branchId}`
    : `/${org?.id}/apps/${app?.id}`

  const { data: policyResult } = useQuery({
    placeholderData: keepPreviousData,
    queryKey: ['app-policy', org?.id, app?.id, policyId],
    queryFn: () =>
      getAppPolicy({ orgId: org.id, appId: app.id, policyId: policyId! }),
    enabled: !!org?.id && !!app?.id && !!policyId,
  })

  const { data: componentsResult } = useQuery({
    placeholderData: keepPreviousData,
    queryKey: ['app-components', org?.id, app?.id],
    queryFn: () => getComponents({ orgId: org.id, appId: app.id }),
    enabled: !!org?.id && !!app?.id,
  })

  const policy = policyResult
  const components = componentsResult?.data ?? []

  const componentNameToId: Record<string, string> = {}
  components.forEach((c) => {
    if (c.name && c.id) {
      componentNameToId[c.name] = c.id
    }
  })

  return (
    <PolicyDetail
      policy={policy}
      appBase={appBase}
      componentNameToId={componentNameToId}
    />
  )
}

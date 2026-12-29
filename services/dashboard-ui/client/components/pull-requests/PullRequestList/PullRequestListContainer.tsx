import { useParams } from 'react-router'
import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { ProviderError } from '@/components/layout/ProviderError'
import { useApp } from '@/hooks/use-app'
import { useOrg } from '@/hooks/use-org'
import { getPreviewSources } from '@/lib'
import type { TAPIError } from '@/types'
import { PullRequestList } from './PullRequestList'

export const PullRequestListContainer = () => {
  const { org } = useOrg()
  const { app } = useApp()
  const params = useParams()
  const orgId = org?.id ?? ''
  const appId = app?.id ?? ''
  const branchId = params.branchId ?? ''

  const sources = useQuery({
    queryKey: ['preview-sources', orgId, appId, branchId],
    queryFn: () => getPreviewSources({ orgId, appId, branchId }),
    enabled: !!orgId && !!appId && !!branchId,
    placeholderData: keepPreviousData,
  })

  if (sources.error && !sources.data) {
    return <ProviderError error={sources.error as TAPIError} />
  }

  return (
    <PullRequestList
      pullRequests={sources.data?.pull_requests ?? []}
      basePath={`/${orgId}/apps/${appId}/branches/${branchId}`}
      isLoading={sources.isPending}
    />
  )
}

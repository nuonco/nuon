import { useQuery } from '@tanstack/react-query'
import { useOrg } from '@/hooks/use-org'
import { getApps, getInstalls } from '@/lib'
import type { TInviteScopeKind } from '@/utils/invite-bindings'

const fetchAll = async <T>(
  fetchPage: (page: { limit: number; offset: number }) => Promise<{
    data: T[]
    pagination: { hasNext: boolean; limit: number }
  }>
) => {
  const items: T[] = []
  let offset = 0
  let hasNext = true
  while (hasNext) {
    const page = await fetchPage({ limit: 100, offset })
    items.push(...(page.data ?? []))
    hasNext = page.pagination.hasNext
    offset += page.pagination.limit
  }
  return items
}

export function useScopeResources(kind: TInviteScopeKind) {
  const { org } = useOrg()

  const appsQuery = useQuery({
    queryKey: ['invite-scope-apps', org?.id],
    queryFn: () => fetchAll((page) => getApps({ orgId: org.id, ...page })),
    enabled: !!org?.id && kind === 'app',
    staleTime: 5 * 60 * 1000,
  })

  const installsQuery = useQuery({
    queryKey: ['invite-scope-installs', org?.id],
    queryFn: () => fetchAll((page) => getInstalls({ orgId: org.id, ...page })),
    enabled: !!org?.id && kind === 'install',
    staleTime: 5 * 60 * 1000,
  })

  const query = kind === 'app' ? appsQuery : installsQuery

  return {
    apps: appsQuery.data,
    installs: installsQuery.data,
    resourcesLoading: kind !== 'org' && !query.data && query.isFetching,
    resourcesError: kind === 'org' || query.data ? null : query.error,
    onRetryResources: () => void query.refetch(),
  }
}

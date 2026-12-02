import { useEffect, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Panel, type IPanel } from '@/components/surfaces/Panel'
import { useInstall } from '@/hooks/use-install'
import { useInstallLink } from '@/hooks/use-install-path'
import { useOrg } from '@/hooks/use-org'
import { api } from '@/lib'
import type { TAPIError, TInstallResourceChanges } from '@/types'
import { DriftChangesDetails } from './DriftChangesDetails'

const PAGE_SIZE = 20

export const DriftChangesPanel = ({
  resourceId,
  resourceName,
  ...props
}: IPanel & { resourceId: string; resourceName?: string }) => {
  const { org } = useOrg()
  const { install } = useInstall()
  const installLink = useInstallLink()
  const [offset, setOffset] = useState(0)
  const enabled =
    !!props.isVisible && !!org?.id && !!install?.id && !!resourceId
  const query = useQuery<TInstallResourceChanges, TAPIError>({
    queryKey: [
      'install-resource-changes',
      org?.id,
      install?.id,
      resourceId,
      offset,
      PAGE_SIZE,
    ],
    queryFn: () =>
      api<TInstallResourceChanges>({
        orgId: org!.id,
        path: `installs/${install!.id}/resources/${resourceId}/changes?offset=${offset}&limit=${PAGE_SIZE}`,
      }),
    enabled,
    retry: 2,
    refetchInterval: (query) =>
      enabled && query.state.data?.refreshing ? 3000 : false,
  })

  useEffect(() => {
    if (
      query.isSuccess &&
      !query.data.refreshing &&
      offset > 0 &&
      offset >= (query.data.total ?? 0)
    ) {
      setOffset(0)
    }
  }, [query.isSuccess, query.data, offset])

  return (
    <Panel
      {...props}
      heading={`${resourceName ?? 'Resource'} · Changes`}
      size="half"
      data-testid="drift-changes-panel"
    >
      <DriftChangesDetails
        data={query.data}
        error={query.error}
        isLoading={query.isPending}
        isFetching={query.isFetching}
        offset={offset}
        limit={PAGE_SIZE}
        onPageChange={setOffset}
        onRetry={() => void query.refetch()}
        sourceDeployHref={(change) =>
          change.source_component_id && change.source_deploy_id
            ? installLink({
                orgId: org?.id,
                installId: install?.id,
                appId: install?.app_id,
                suffix: `/components/${change.source_component_id}/deploys/${change.source_deploy_id}`,
              })
            : undefined
        }
      />
    </Panel>
  )
}

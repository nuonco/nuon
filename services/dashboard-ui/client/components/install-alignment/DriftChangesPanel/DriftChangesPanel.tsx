import { useEffect, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Text } from '@/components/common/Text'
import { Panel, type IPanel } from '@/components/surfaces/Panel'
import { useInstall } from '@/hooks/use-install'
import { useInstallLink } from '@/hooks/use-install-path'
import { useOrg } from '@/hooks/use-org'
import { api } from '@/lib'
import type { TAPIError, TInstallResourceDrift } from '@/types'
import { DriftChangesDetails } from './DriftChangesDetails'

const PAGE_SIZE = 20

const useResourceDrift = (
  kind: 'input' | 'output',
  resourceId: string,
  isVisible: boolean
) => {
  const { org } = useOrg()
  const { install } = useInstall()
  const [offset, setOffset] = useState(0)
  const query = useQuery<TInstallResourceDrift, TAPIError>({
    queryKey: [
      `install-resource-${kind}s-drift`,
      org?.id,
      install?.id,
      resourceId,
      offset,
      PAGE_SIZE,
    ],
    queryFn: () =>
      api<TInstallResourceDrift>({
        orgId: org!.id,
        path: `installs/${install!.id}/resources/${resourceId}/${kind}s-drift?offset=${offset}&limit=${PAGE_SIZE}`,
      }),
    enabled: isVisible && !!org?.id && !!install?.id && !!resourceId,
    retry: 2,
  })

  useEffect(() => {
    if (query.isSuccess && offset > 0 && offset >= (query.data.total ?? 0)) {
      setOffset(0)
    }
  }, [query.isSuccess, query.data, offset])

  return {
    kind,
    data: query.data,
    error: query.error,
    isLoading: query.isPending,
    isFetching: query.isFetching,
    offset,
    limit: PAGE_SIZE,
    onPageChange: setOffset,
    onRetry: () => void query.refetch(),
  }
}

export const DriftChangesPanel = ({
  resourceId,
  resourceName,
  ...props
}: IPanel & { resourceId: string; resourceName?: string }) => {
  const { org } = useOrg()
  const { install } = useInstall()
  const installLink = useInstallLink()
  const inputs = useResourceDrift('input', resourceId, !!props.isVisible)
  const outputs = useResourceDrift('output', resourceId, !!props.isVisible)
  const noChanges = [inputs, outputs].every(
    ({ data, error, isLoading }) =>
      !isLoading &&
      !error &&
      !data?.total &&
      data?.state !== 'changed' &&
      data?.state !== 'unknown'
  )

  return (
    <Panel
      {...props}
      heading={`${resourceName ?? 'Resource'} · Changes`}
      size="half"
      data-testid="drift-changes-panel"
    >
      <div
        className="flex flex-col gap-6 shrink-0"
        data-testid="drift-changes-details"
      >
        <Text variant="subtext" theme="neutral">
          Removed lines show previously applied or consumed values. Added lines
          show desired inputs or current upstream outputs. Sensitive input
          values are masked.
        </Text>
        <DriftChangesDetails {...inputs} />
        <DriftChangesDetails
          {...outputs}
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
        {noChanges ? (
          <Text variant="subtext" theme="neutral">
            No input or output changes found.
          </Text>
        ) : null}
      </div>
    </Panel>
  )
}

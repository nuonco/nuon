import { useState } from 'react'
import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { useInstall } from '@/hooks/use-install'
import { useInstallLink } from '@/hooks/use-install-path'
import { useOrg } from '@/hooks/use-org'
import { getInstallAction } from '@/lib'
import { ActionRunHistory } from './ActionRunHistory'

const HISTORY_LIMIT = 10

export const ActionRunHistoryContainer = ({
  actionId,
  name,
}: {
  actionId: string
  name: string
}) => {
  const { org } = useOrg()
  const { install } = useInstall()
  const installLink = useInstallLink()
  const [offset, setOffset] = useState(0)

  const { data, isLoading } = useQuery({
    placeholderData: keepPreviousData,
    queryKey: [
      'install-action-history',
      org?.id,
      install?.id,
      actionId,
      offset,
    ],
    queryFn: () =>
      getInstallAction({
        orgId: org!.id,
        installId: install!.id,
        actionId,
        limit: HISTORY_LIMIT,
        offset,
      }),
    enabled: !!org?.id && !!install?.id && !!actionId,
  })

  const runs = data?.runs ?? []

  return (
    <ActionRunHistory
      actionId={actionId}
      basePath={installLink({
        installId: install?.id,
        appId: install?.app_id,
      })}
      hasNext={runs.length >= HISTORY_LIMIT}
      isLoading={isLoading}
      name={name}
      offset={offset}
      onNext={() => setOffset((current) => current + HISTORY_LIMIT)}
      onPrevious={() =>
        setOffset((current) => Math.max(current - HISTORY_LIMIT, 0))
      }
      runs={runs}
    />
  )
}

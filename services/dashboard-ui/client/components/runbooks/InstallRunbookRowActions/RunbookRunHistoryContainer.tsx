import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { useInstall } from '@/hooks/use-install'
import { useInstallLink } from '@/hooks/use-install-path'
import { useOrg } from '@/hooks/use-org'
import { getInstallRunbook } from '@/lib'
import { RunbookRunHistory } from './RunbookRunHistory'

export const RunbookRunHistoryContainer = ({
  runbookId,
  runbookName,
}: {
  runbookId: string
  runbookName: string
}) => {
  const { org } = useOrg()
  const { install } = useInstall()
  const installLink = useInstallLink()

  const { data, isLoading } = useQuery({
    placeholderData: keepPreviousData,
    queryKey: ['install-runbook', org?.id, install?.id, runbookId],
    queryFn: () =>
      getInstallRunbook({
        orgId: org!.id,
        installId: install!.id,
        runbookId,
      }),
    enabled: !!org?.id && !!install?.id && !!runbookId,
  })

  return (
    <RunbookRunHistory
      basePath={installLink({
        installId: install?.id,
        appId: install?.app_id,
      })}
      isLoading={isLoading}
      runbookName={runbookName}
      runs={data?.runs ?? []}
    />
  )
}

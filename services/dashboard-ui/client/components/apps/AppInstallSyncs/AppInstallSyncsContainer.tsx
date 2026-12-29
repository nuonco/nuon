import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Navigate } from 'react-router'
import { AdminDashboardLink } from '@/components/admin/AdminDashboardLink'
import { AppInstallSyncsTimeline } from '@/components/apps/AppInstallSyncsTimeline'
import { ManageInstallsConfigButton } from '@/components/apps/ManageInstallsConfig'
import { Button } from '@/components/common/Button'
import { Text } from '@/components/common/Text'
import { Toast } from '@/components/surfaces/Toast'
import { useApp } from '@/hooks/use-app'
import { useOrg } from '@/hooks/use-org'
import { useToast } from '@/hooks/use-toast'
import { getAppInstallsConfig, triggerAppInstallSync } from '@/lib'
import type { TAPIError } from '@/types'
import { AppInstallSyncs } from './AppInstallSyncs'

export const AppInstallSyncsContainer = () => {
  const { org } = useOrg()
  const { app } = useApp()
  const { addToast } = useToast()
  const queryClient = useQueryClient()
  const hasInstallSyncing = !!org?.features?.['app-install-syncing']

  const { data: installsConfig } = useQuery({
    placeholderData: keepPreviousData,
    queryKey: ['app-installs-config', org?.id, app?.id],
    queryFn: () => getAppInstallsConfig({ appId: app!.id, orgId: org!.id }),
    enabled: hasInstallSyncing && !!org?.id && !!app?.id,
  })

  const { mutate: triggerSync, isPending } = useMutation({
    mutationFn: () =>
      triggerAppInstallSync({ appId: app!.id, orgId: org!.id }),
    onSuccess: () => {
      queryClient.invalidateQueries({
        queryKey: ['app-install-syncs', org?.id, app?.id],
      })
      addToast(
        <Toast heading="Sync triggered" theme="info">
          <Text>Syncing install configs for {app?.name}.</Text>
        </Toast>
      )
    },
    onError: (err: TAPIError) => {
      addToast(
        <Toast heading="Sync failed" theme="error">
          <Text>{err?.error || 'Unable to trigger sync.'}</Text>
        </Toast>
      )
    },
  })

  if (org && !hasInstallSyncing) {
    return <Navigate to={`/${org.id}/apps/${app?.id}`} replace />
  }

  return (
    <AppInstallSyncs
      installsConfig={installsConfig}
      actions={
        <>
          <AdminDashboardLink
            path={`/queues?owner_id=${app?.id}&owner_type=apps&name=app-install-syncs`}
            label="View queue"
          />
          <ManageInstallsConfigButton />
          <Button
            variant="primary"
            onClick={() => triggerSync()}
            disabled={isPending}
          >
            {isPending ? 'Syncing installs' : 'Sync now'}
          </Button>
        </>
      }
      timeline={<AppInstallSyncsTimeline shouldPoll />}
    />
  )
}

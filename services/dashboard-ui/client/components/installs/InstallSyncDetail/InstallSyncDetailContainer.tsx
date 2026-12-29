import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Text } from '@/components/common/Text'
import { Toast } from '@/components/surfaces/Toast'
import { useToast } from '@/hooks/use-toast'
import { approveWorkflowStep } from '@/lib'
import type { TAPIError, TAppInstallConfigSync } from '@/types'
import { InstallSyncDetail } from './InstallSyncDetail'

export interface IInstallSyncDetailContainer {
  sync: TAppInstallConfigSync
  orgId: string
  appId: string
  syncId: string
}

export const InstallSyncDetailContainer = ({
  sync,
  orgId,
  appId,
  syncId,
}: IInstallSyncDetailContainer) => {
  const { addToast } = useToast()
  const queryClient = useQueryClient()
  const syncQueryKey = ['app-install-sync', orgId, appId, syncId]

  const approvalStep = sync.workflow?.steps?.find(
    (s) =>
      s.execution_type === 'approval' &&
      s.status?.status === 'approval-awaiting' &&
      s.approval?.id &&
      !s.approval?.response
  )
  const workflowId = sync.workflow?.id

  const { mutate: respond, isPending } = useMutation({
    mutationFn: (responseType: 'approve' | 'deny-skip-current') =>
      approveWorkflowStep({
        orgId,
        workflowId: workflowId!,
        workflowStepId: approvalStep?.id ?? '',
        approvalId: approvalStep!.approval!.id!,
        body: { response_type: responseType, note: '' },
      }),
    onSuccess: (_, responseType) => {
      queryClient.invalidateQueries({ queryKey: syncQueryKey })
      addToast(
        <Toast
          heading={
            responseType === 'approve'
              ? 'Install creation approved'
              : 'Install creation denied'
          }
          theme={responseType === 'approve' ? 'success' : 'info'}
        >
          <Text>
            {responseType === 'approve'
              ? 'Creating installs and continuing sync.'
              : 'Skipped install creation.'}
          </Text>
        </Toast>
      )
    },
    onError: (err: TAPIError) => {
      addToast(
        <Toast heading="Response failed" theme="error">
          <Text>{err?.error || 'Unable to respond to approval.'}</Text>
        </Toast>
      )
    },
  })

  return (
    <InstallSyncDetail
      sync={sync}
      orgId={orgId}
      appId={appId}
      syncId={syncId}
      approvalPending={isPending}
      onApprove={() => respond('approve')}
      onDeny={() => respond('deny-skip-current')}
    />
  )
}

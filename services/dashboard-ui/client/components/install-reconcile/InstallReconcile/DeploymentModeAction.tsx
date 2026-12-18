import { useNavigate } from 'react-router'
import { Button } from '@/components/common/Button'
import { Text } from '@/components/common/Text'
import { Toast } from '@/components/surfaces/Toast'
import { useInstallPage } from '@/hooks/use-install-path'
import { useInstallReconcile } from '@/hooks/use-install-reconcile'
import { useSetInstallReconcileMode } from '@/hooks/use-set-install-reconcile-mode'
import { useSurfaces } from '@/hooks/use-surfaces'
import { useToast } from '@/hooks/use-toast'
import { usesReconcileHistory } from '@/lib/install-path'
import { EnterReconcileModeModal } from './EnterReconcileModeModal'
import { ExitReconcileModeModal } from './ExitReconcileModeModal'

type TModalHostProps = {
  modalId?: string
  modalKey?: string
  isVisible?: boolean
}

export const DeploymentModeAction = () => {
  const { org, install, nested } = useInstallPage()
  const { addModal } = useSurfaces()
  if (!nested || !org?.features?.reconcile) return null
  if (usesReconcileHistory(org.features, install.reconcile_mode)) return null
  return (
    <Button
      variant="secondary"
      onClick={() => addModal(<EnterModeModalHost />, 'enter-reconcile-mode')}
    >
      Enable reconcile mode
    </Button>
  )
}

const EnterModeModalHost = ({
  modalId,
  modalKey,
  isVisible,
}: TModalHostProps) => {
  const { data, error, isFetching } = useInstallReconcile()
  const { href } = useInstallPage()
  const navigate = useNavigate()
  const setMode = useSetInstallReconcileMode()
  const { addToast } = useToast()
  const { removeModal } = useSurfaces()

  const close = () => {
    if (modalId) removeModal(modalId, modalKey)
  }

  return (
    <EnterReconcileModeModal
      modalId={modalId}
      modalKey={modalKey}
      isVisible={isVisible}
      activeDeployments={data?.active_deployments}
      exemptRunbooks={data?.exempt_runbooks}
      error={error ?? setMode.error}
      isSubmitting={setMode.isPending || !data || !!error || isFetching}
      onConfirm={(mode, cancelActive) => {
        setMode.mutate(
          { mode, cancel_active_deployments: cancelActive },
          {
            onSuccess: (updated) => {
              addToast(
                <Toast
                  heading={
                    mode === 'continuous'
                      ? 'Continuous reconcile on'
                      : 'Manual reconcile on'
                  }
                  theme="success"
                >
                  <Text>
                    {updated.draining
                      ? 'Waiting for active deployments to stop after their current step group.'
                      : mode === 'continuous'
                        ? 'Changes to configuration, inputs, outputs, and state drift now reconcile automatically.'
                        : 'Deployments are paused until you exit reconcile mode.'}
                  </Text>
                </Toast>
              )
              close()
              void navigate(href('/reconcile'))
            },
          }
        )
      }}
    />
  )
}

export const ExitModeModalHost = ({
  modalId,
  modalKey,
  isVisible,
}: TModalHostProps) => {
  const { href } = useInstallPage()
  const navigate = useNavigate()
  const setMode = useSetInstallReconcileMode()
  const { data: reconcile } = useInstallReconcile()
  const { addToast } = useToast()
  const { removeModal } = useSurfaces()

  const close = () => {
    if (modalId) removeModal(modalId, modalKey)
  }

  return (
    <ExitReconcileModeModal
      hasFreezes={!!reconcile?.freezes?.length}
      modalId={modalId}
      modalKey={modalKey}
      isVisible={isVisible}
      error={setMode.error}
      isSubmitting={setMode.isPending}
      onConfirm={() => {
        setMode.mutate(
          { mode: 'off' },
          {
            onSuccess: () => {
              addToast(
                <Toast heading="Reconcile mode off" theme="success">
                  <Text>
                    Deployments and app branch rollouts run normally again.
                  </Text>
                </Toast>
              )
              close()
              void navigate(href('/deployments'))
            },
          }
        )
      }}
    />
  )
}

import { useMutation, useQueryClient } from '@tanstack/react-query'
import { isConfigManaged } from '@/utils/is-config-managed'
import { Button, type IButtonAsButton } from '@/components/common/Button'
import { Icon } from '@/components/common/Icon'
import { Text } from '@/components/common/Text'
import { Toast } from '@/components/surfaces/Toast'
import type { IModal } from '@/components/surfaces/Modal'
import { useOrg } from '@/hooks/use-org'
import { useInstall } from '@/hooks/use-install'
import { useToast } from '@/hooks/use-toast'
import { useSurfaces } from '@/hooks/use-surfaces'
import { addInstallLabels, removeInstallLabels } from '@/lib'
import { EditLabelsModal } from './EditLabels'

const MANAGED_BY_CONFIG_TIP = 'Managed by config. Disable config sync to edit.'

export const EditLabelsModalContainer = ({ ...props }: IModal) => {
  const { removeModal } = useSurfaces()
  const { org } = useOrg()
  const { install } = useInstall()
  const { addToast } = useToast()
  const queryClient = useQueryClient()

  // Template-managed keys edit as template text so saving unchanged rows
  // round-trips the template instead of converting the label to static.
  // App-default keys are excluded — they are read-only per install.
  const defaultLabels = install?.app_default_labels || {}
  const currentLabels: Record<string, string> = Object.fromEntries(
    Object.entries({
      ...(install?.labels || {}),
      ...(install?.label_templates || {}),
    }).filter(([key]) => !(key in defaultLabels)),
  )

  const { mutate, isPending, error } = useMutation({
    mutationFn: async (newLabels: Record<string, string>) => {
      const currentKeys = Object.keys(currentLabels)
      const newKeys = Object.keys(newLabels)
      const removedKeys = currentKeys.filter((k) => !newKeys.includes(k))

      if (removedKeys.length > 0) {
        await removeInstallLabels({
          body: { keys: removedKeys },
          installId: install.id,
          orgId: org.id,
        })
      }

      if (newKeys.length > 0) {
        return addInstallLabels({
          body: { labels: newLabels },
          installId: install.id,
          orgId: org.id,
        })
      }
    },
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['install', install.id] })
      queryClient.invalidateQueries({ queryKey: ['installs'] })
      addToast(
        <Toast heading="Labels updated" theme="success">
          <Text>Labels updated for {install.name}.</Text>
        </Toast>,
      )
      removeModal(props.modalId)
    },
  })

  return (
    <EditLabelsModal
      {...props}
      labels={currentLabels}
      defaultLabels={defaultLabels}
      isPending={isPending}
      error={error}
      onSubmit={(labels) => mutate(labels)}
    />
  )
}

export const EditLabelsButton = ({ ...props }: IButtonAsButton) => {
  const { addModal } = useSurfaces()
  const { install } = useInstall()

  const isManagedByConfig = isConfigManaged(install)

  const handleClick = () => {
    const modal = <EditLabelsModalContainer />
    addModal(modal)
  }

  if (isManagedByConfig) {
    return (
      <Button
        disabled
        tooltipProps={{
          tipContent: MANAGED_BY_CONFIG_TIP,
          position: 'left',
          tipContentClassName:
            '!whitespace-normal !w-auto max-w-[200px] text-xs',
          className: 'w-full',
        }}
        {...props}
      >
        Edit labels
        <Icon variant="TagIcon" />
      </Button>
    )
  }

  return (
    <Button onClick={handleClick} {...props}>
      Edit labels
      <Icon variant="TagIcon" />
    </Button>
  )
}

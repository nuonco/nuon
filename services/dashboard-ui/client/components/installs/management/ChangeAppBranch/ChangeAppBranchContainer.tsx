import { useState } from 'react'
import {
  keepPreviousData,
  useMutation,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query'
import { Button } from '@/components/common/Button'
import { Icon } from '@/components/common/Icon'
import { Text } from '@/components/common/Text'
import type { IModal } from '@/components/surfaces/Modal'
import { Toast } from '@/components/surfaces/Toast'
import { useOrg } from '@/hooks/use-org'
import { useSurfaces } from '@/hooks/use-surfaces'
import { useToast } from '@/hooks/use-toast'
import { getInstallAppBranches, moveInstallAppBranch } from '@/lib'
import type { TAppBranch, TInstall } from '@/types'
import {
  ChangeAppBranchModal,
  type TBranchGroupAssignmentMode,
} from './ChangeAppBranchModal'

interface IChangeAppBranchContainer extends IModal {
  install: TInstall
  onSuccess?: () => void
}

export const ChangeAppBranchContainer = ({
  install,
  onSuccess,
  ...props
}: IChangeAppBranchContainer) => {
  const { org } = useOrg()
  const { addToast } = useToast()
  const { removeModal } = useSurfaces()
  const queryClient = useQueryClient()
  const [targetBranch, setTargetBranch] = useState<TAppBranch | null>(null)
  const [targetGroup, setTargetGroup] = useState('')
  const [assignmentMode, setAssignmentMode] =
    useState<TBranchGroupAssignmentMode | null>(null)

  const { data: branchList } = useQuery({
    placeholderData: keepPreviousData,
    queryKey: ['install-app-branches', org?.id, install.id],
    queryFn: () =>
      getInstallAppBranches({
        installId: install.id,
        orgId: org!.id,
        limit: 100,
      }),
    enabled: !!org?.id && !!install.id,
  })

  const { mutate: moveInstall, isPending } = useMutation({
    mutationFn: () => {
      const group = targetBranch?.configs
        ?.at(0)
        ?.install_groups?.find((candidate) => candidate.name === targetGroup)
      return moveInstallAppBranch({
        installId: install.id,
        orgId: org!.id,
        body: {
          app_branch_id: targetBranch!.id,
          app_branch_group:
            assignmentMode === 'explicit' ? targetGroup : undefined,
          labels:
            assignmentMode === 'labels'
              ? (group?.label_selector?.match_labels ?? {})
              : undefined,
        },
      })
    },
    onSuccess: () => {
      addToast(
        <Toast heading="Branch changed" theme="success">
          <Text>
            Moved {install.name} to {targetBranch?.name}. A reconciliation
            workflow has started.
          </Text>
        </Toast>
      )
      queryClient.invalidateQueries({
        queryKey: ['install', org?.id, install.id],
      })
      queryClient.invalidateQueries({ queryKey: ['installs'] })
      queryClient.invalidateQueries({
        queryKey: ['install-current-app-branch-run', org?.id, install.id],
      })
      removeModal(props.modalId)
      onSuccess?.()
    },
    onError: (err: any) => {
      addToast(
        <Toast heading="Branch change failed" theme="error">
          <Text>
            {err?.error ||
              err?.description ||
              'Unable to move install to the selected branch.'}
          </Text>
        </Toast>
      )
    },
  })

  return (
    <ChangeAppBranchModal
      install={install}
      targetBranch={targetBranch}
      targetGroup={targetGroup}
      assignmentMode={assignmentMode}
      branches={branchList?.data ?? []}
      isPending={isPending}
      onSelectBranch={(branch) => {
        setTargetBranch(branch)
        setTargetGroup('')
        setAssignmentMode(null)
      }}
      onSelectGroup={(groupName) => {
        setTargetGroup(groupName)
        const group = targetBranch?.configs
          ?.at(0)
          ?.install_groups?.find((candidate) => candidate.name === groupName)
        setAssignmentMode(group?.default ? 'default' : null)
      }}
      onSelectAssignmentMode={setAssignmentMode}
      onConfirm={() => targetBranch && moveInstall()}
      {...props}
    />
  )
}

interface IChangeAppBranchButton {
  install: TInstall
  onSuccess?: () => void
  compact?: boolean
  iconOnly?: boolean
}

export const ChangeAppBranchButton = ({
  install,
  onSuccess,
  compact = false,
  iconOnly = false,
}: IChangeAppBranchButton) => {
  const { addModal } = useSurfaces()

  return (
    <Button
      variant={iconOnly ? 'icon' : 'secondary'}
      size={iconOnly ? 'xs' : compact ? 'sm' : 'md'}
      aria-label={iconOnly ? 'Change app branch' : undefined}
      tooltipProps={iconOnly ? { tipContent: 'Change app branch' } : undefined}
      onClick={() =>
        addModal(
          <ChangeAppBranchContainer install={install} onSuccess={onSuccess} />
        )
      }
    >
      <Icon
        variant={compact || iconOnly ? 'PencilSimpleLineIcon' : 'GitBranchIcon'}
        size={iconOnly ? 12 : 16}
      />
      {iconOnly ? null : compact ? 'Edit' : 'Change branch'}
    </Button>
  )
}

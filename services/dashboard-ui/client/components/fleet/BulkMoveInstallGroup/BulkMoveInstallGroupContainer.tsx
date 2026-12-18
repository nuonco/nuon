import { useEffect, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Text } from '@/components/common/Text'
import { carryForwardBranchConfigRequest } from '@/components/branches/shared/branch-config-request'
import { labelChangesForGroupMove } from '@/components/installs/management/ChangeInstallGroup/label-changes'
import type { IModal } from '@/components/surfaces/Modal'
import { Toast } from '@/components/surfaces/Toast'
import { useOrg } from '@/hooks/use-org'
import { useSurfaces } from '@/hooks/use-surfaces'
import { useToast } from '@/hooks/use-toast'
import {
  createBranchConfig,
  getAppBranch,
  moveInstallAppBranch,
} from '@/lib'
import type { TAppFleetInstall } from '@/types'
import { latestBranchConfig } from '@/utils/branch-utils'
import {
  BulkMoveInstallGroupModal,
  type TBulkMoveMode,
} from './BulkMoveInstallGroupModal'

export interface IBulkMoveInstallGroupContainer extends IModal {
  appId: string
  branchId: string
  branchName?: string
  currentGroup?: string
  installs: TAppFleetInstall[]
  onSuccess?: () => void
}

export const BulkMoveInstallGroupContainer = ({
  appId,
  branchId,
  branchName,
  currentGroup,
  installs,
  onSuccess,
  ...props
}: IBulkMoveInstallGroupContainer) => {
  const { org } = useOrg()
  const { addToast } = useToast()
  const { removeModal } = useSurfaces()
  const queryClient = useQueryClient()
  const [mode, setMode] = useState<TBulkMoveMode>('existing')
  const [targetGroup, setTargetGroup] = useState('')
  const [newGroupName, setNewGroupName] = useState('')
  const [newGroupNameError, setNewGroupNameError] = useState<string>()

  const {
    data: branch,
    isLoading,
    isError,
  } = useQuery({
    queryKey: ['fleet-bulk-move-branch', org?.id, appId, branchId],
    queryFn: () =>
      getAppBranch({
        appId,
        branchId,
        orgId: org!.id,
        latestConfig: true,
      }),
    enabled: !!org?.id && !!appId && !!branchId,
  })

  const currentConfig = branch ? latestBranchConfig(branch) : undefined
  const groups = currentConfig?.install_groups ?? []
  const resolvedBranchName = branchName ?? branch?.name ?? branchId

  useEffect(() => {
    if (isLoading || isError || !branch) return
    const destinations = (currentConfig?.install_groups ?? []).filter(
      (group) => group.name && group.name !== currentGroup
    )
    if (destinations.length === 0) setMode('create')
  }, [isLoading, isError, branch, currentConfig?.install_groups, currentGroup])

  const invalidateFleet = () => {
    queryClient.invalidateQueries({ queryKey: ['app-fleet'] })
    queryClient.invalidateQueries({ queryKey: ['app-fleet-installs'] })
    queryClient.invalidateQueries({ queryKey: ['installs'] })
    queryClient.invalidateQueries({
      queryKey: ['app-branch', org?.id, appId, branchId],
    })
    queryClient.invalidateQueries({
      queryKey: ['branch-configs', org?.id, appId, branchId],
    })
  }

  const moveInstalls = async (groupName: string) => {
    const destination = groups.find((group) => group.name === groupName)
    const results = await Promise.allSettled(
      installs.map((install) => {
        if (!install.id) {
          return Promise.reject(new Error('Install is missing an id'))
        }
        const labelChanges = labelChangesForGroupMove(
          install.labels,
          destination
        )
        return moveInstallAppBranch({
          installId: install.id,
          orgId: org!.id,
          body: {
            app_branch_id: branchId,
            app_branch_group: groupName,
            ...(labelChanges.length > 0
              ? {
                  labels: Object.fromEntries(
                    labelChanges.map((change) => [change.key, change.to])
                  ),
                }
              : {}),
          },
        })
      })
    )

    const failed = results.filter((result) => result.status === 'rejected')
    const moved = results.length - failed.length
    return { moved, failed: failed.length }
  }

  const { mutate: submit, isPending } = useMutation({
    mutationFn: async ({
      groupName,
      created,
    }: {
      groupName: string
      created: boolean
    }) => {
      if (created) {
        const existingGroups =
          carryForwardBranchConfigRequest(currentConfig).install_groups ?? []
        await createBranchConfig({
          appId,
          branchId,
          orgId: org!.id,
          request: carryForwardBranchConfigRequest(currentConfig, {
            install_groups: [
              ...existingGroups,
              {
                name: groupName,
                order: existingGroups.length,
                max_parallel: 1,
                approval_option: 'prompt',
                install_approval_option: 'prompt',
              },
            ],
          }),
        })
      }

      return {
        groupName,
        created,
        ...(await moveInstalls(groupName)),
      }
    },
    onSuccess: ({ groupName, created, moved, failed }) => {
      if (failed > 0 && moved === 0) {
        addToast(
          <Toast heading="Install group move failed" theme="error">
            <Text>
              None of the selected installs could be moved to {groupName}.
            </Text>
          </Toast>
        )
        invalidateFleet()
        return
      }

      if (failed > 0) {
        addToast(
          <Toast heading="Some installs could not be moved" theme="warn">
            <Text>
              Moved {moved} of {installs.length} install
              {installs.length === 1 ? '' : 's'} to {groupName}. {failed}{' '}
              failed.
            </Text>
          </Toast>
        )
      } else {
        addToast(
          <Toast
            heading={created ? 'Install group created' : 'Installs moved'}
            theme="success"
          >
            <Text>
              {created ? `Created ${groupName} and moved` : 'Moved'} {moved}{' '}
              install{moved === 1 ? '' : 's'}. A reconciliation workflow has
              started.
            </Text>
          </Toast>
        )
      }

      invalidateFleet()
      removeModal(props.modalId)
      onSuccess?.()
    },
    onError: (err: {
      error?: string
      description?: string
      message?: string
    }) => {
      addToast(
        <Toast heading="Install group move failed" theme="error">
          <Text>
            {err?.error ||
              err?.description ||
              err?.message ||
              'Unable to move the selected installs.'}
          </Text>
        </Toast>
      )
    },
  })

  const onModeChange = (next: TBulkMoveMode) => {
    setMode(next)
    setNewGroupNameError(undefined)
  }

  const onNewGroupNameChange = (name: string) => {
    setNewGroupName(name)
    setNewGroupNameError(undefined)
  }

  const onConfirm = () => {
    if (mode === 'existing') {
      if (!targetGroup) return
      submit({ groupName: targetGroup, created: false })
      return
    }

    const name = newGroupName.trim()
    if (!name) {
      setNewGroupNameError('Enter a group name')
      return
    }
    if (groups.some((group) => group.name === name)) {
      setNewGroupNameError('A group with this name already exists')
      return
    }
    setNewGroupNameError(undefined)
    submit({ groupName: name, created: true })
  }

  return (
    <BulkMoveInstallGroupModal
      installs={installs}
      branchName={resolvedBranchName}
      currentGroup={currentGroup}
      groups={groups}
      mode={mode}
      targetGroup={targetGroup}
      newGroupName={newGroupName}
      newGroupNameError={newGroupNameError}
      isPending={isPending}
      isLoading={isLoading}
      loadFailed={isError}
      onModeChange={onModeChange}
      onSelectGroup={setTargetGroup}
      onNewGroupNameChange={onNewGroupNameChange}
      onConfirm={onConfirm}
      {...props}
    />
  )
}
